package handlers

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	bifrost "github.com/maximhq/bifrost/core"
	"github.com/maximhq/bifrost/core/schemas"

	"github.com/stables-dev/stables/gateway/internal/googlecloud"
	"github.com/stables-dev/stables/gateway/internal/providers/minimaxmedia"
	"github.com/stables-dev/stables/gateway/internal/usage"
	"github.com/stables-dev/stables/gateway/plugins/auth"
)

// File-local error messages to eliminate S1192 / literal duplication.
const (
	errInvalidJSON   = "invalid JSON"
	errModelRequired = "model is required"
)

// ModalityHandler serves non-chat modality endpoints: TTS, STT, embeddings, image generation.
// These bypass the routing engine and go directly to the target provider via Bifrost.
type ModalityHandler struct {
	gateway      *bifrost.Bifrost
	logger       *usage.Logger
	googleAudio  *googlecloud.AudioClient // nil if Google Cloud not configured
	minimaxMedia *minimaxmedia.Client     // nil if MINIMAX_API_KEY missing
	bh           *BifrostHelper           // shared Bifrost call + logging helpers
	byokResolver ModalityBYOKResolver     // nil-safe: no BYOK resolution if nil
}

// NewModalityHandler creates a handler for non-chat modalities.
func NewModalityHandler(gw *bifrost.Bifrost, logger *usage.Logger) *ModalityHandler {
	// Pass nil interface (not typed-nil) so BifrostHelper.gateway == nil check works.
	var gwIface bifrostGateway
	if gw != nil {
		gwIface = gw
	}
	return &ModalityHandler{
		gateway: gw,
		logger:  logger,
		bh:      NewBifrostHelper(gwIface, logger),
	}
}

// SetGoogleAudio attaches the Google Cloud audio client for TTS/STT.
func (h *ModalityHandler) SetGoogleAudio(c *googlecloud.AudioClient) {
	h.googleAudio = c
}

// SetMiniMaxMedia attaches the MiniMax media client for TTS + image generation.
func (h *ModalityHandler) SetMiniMaxMedia(c *minimaxmedia.Client) {
	h.minimaxMedia = c
}

// SECTION: Shared handler preamble — extracted to eliminate S1192 duplication

// prepareModalityHandler injects request ID, reads and limits the body, and defers close.
// Returns the raw body bytes, or nil if an error was already written to w (caller must return).
func prepareModalityHandler(w http.ResponseWriter, r *http.Request) []byte {
	r = withRequestID(r)
	w.Header().Set("X-Request-ID", requestIDFromContext(r.Context()))

	body := readLimitedBody(w, r)
	if body == nil {
		return nil // error already written to w
	}
	defer r.Body.Close()
	return body
}

// Speech handles POST /v1/audio/speech — text-to-speech.
// OpenAI payload: {model, input, voice, response_format?, speed?, instructions?}.
// Bifrost requires Input + Params to be structured — RawRequestBody alone is
// silently ignored (it returned 502 "speech input not provided"). We decode
// the OpenAI fields and fill the Bifrost schema natively.
func (h *ModalityHandler) Speech(w http.ResponseWriter, r *http.Request) {
	body := prepareModalityHandler(w, r)
	if body == nil {
		return
	}

	var payload struct {
		Model          string   `json:"model"`
		Provider       string   `json:"provider,omitempty"`
		Input          string   `json:"input"`
		Voice          string   `json:"voice"`
		ResponseFormat string   `json:"response_format"`
		Speed          *float64 `json:"speed,omitempty"`
		Instructions   string   `json:"instructions,omitempty"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		writeJSONError(w, http.StatusBadRequest, errInvalidJSON)
		return
	}
	if payload.Model == "" {
		writeJSONError(w, http.StatusBadRequest, errModelRequired)
		return
	}
	if payload.Input == "" {
		writeJSONError(w, http.StatusBadRequest, "input is required")
		return
	}

	if payload.Model == googlecloud.TTSModel {
		googleSpeech(w, r, body, h.googleAudio, h.bh)
		return
	}
	if speechMatchesMinimax(payload.Model) {
		minimaxSpeech(w, r, body, h.minimaxMedia, h.bh)
		return
	}

	provider := resolveModalityProvider(payload.Provider, payload.Model, "speech")

	if rejectUnsupportedModality(w, string(provider), "tts") {
		return
	}

	byokCred, err := h.applyModalityBYOK(r, string(provider))
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "BYOK resolver error")
		return
	}

	bifrostReq := &schemas.BifrostSpeechRequest{
		Provider: provider,
		Model:    payload.Model,
		Input:    &schemas.SpeechInput{Input: payload.Input},
	}
	applySpeechParams(bifrostReq, payload.Voice, payload.ResponseFormat, payload.Speed, payload.Instructions)

	// Speech builds Input+Params natively — don't set UseRawRequestBody or
	// Bifrost ships a nil body to OpenAI and we get back "We could not parse
	// the JSON body of your request". Transcription's multipart path works
	// because its provider implementation tolerates that combination; Speech's
	// doesn't.
	ctx := newNativeBifrostContext(r, 60*time.Second)
	applyModalityDirectKey(ctx, byokCred)
	start := time.Now()
	cid := clientIDFromRequest(r)

	audio, bifrostErr := h.bh.CallSpeech(ctx, bifrostReq)
	latencyMs := int(time.Since(start).Milliseconds())

	if bifrostErr != nil {
		h.bh.HandleModalityError(w, r, bifrostErr, buildModalityContext(cid, payload.Model, payload.Model, provider, latencyMs, "speech", "tts"))
		return
	}

	h.bh.LogModality(r, buildModalityContext(cid, payload.Model, payload.Model, provider, latencyMs, "speech", "tts"), "")
	writeModalityBYOKHeaders(w, string(provider), byokCred)
	_ = h.bh.WriteSpeechResponseWithFormat(w, audio, string(provider), payload.ResponseFormat)
}

// Transcription handles POST /v1/audio/transcriptions.
// OpenAI SDKs always send multipart/form-data (file + form fields). JSON is
// allowed as a backward-compat carrier for internal clients that already
// uploaded the audio elsewhere and just want provider routing. Dispatch on
// Content-Type so neither path falls through to the other.
func (h *ModalityHandler) Transcription(w http.ResponseWriter, r *http.Request) {
	contentType := r.Header.Get("Content-Type")
	if isMultipartContentType(contentType) {
		h.transcriptionMultipart(w, r, contentType)
		return
	}
	h.transcriptionJSON(w, r)
}

// transcriptionMultipart handles the native OpenAI-style upload.
func (h *ModalityHandler) transcriptionMultipart(w http.ResponseWriter, r *http.Request, contentType string) {
	body := prepareModalityHandler(w, r)
	if body == nil {
		return
	}

	parsed, err := parseTranscriptionMultipart(body, contentType)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "multipart parse: "+err.Error())
		return
	}
	if parsed.Model == "" {
		writeJSONError(w, http.StatusBadRequest, errModelRequired)
		return
	}
	if len(parsed.File) == 0 {
		writeJSONError(w, http.StatusBadRequest, "file part is required")
		return
	}

	// Google Cloud STT: reassemble a minimal JSON body so the existing
	// googleTranscription helper keeps working without a signature change.
	if parsed.Model == googlecloud.STTModel {
		googleTranscription(w, r, body, h.googleAudio, h.bh)
		return
	}

	effectiveModel := aliasTranscriptionModel(parsed.Model)
	provider := resolveModalityProvider(parsed.Provider, effectiveModel, "transcription")

	if rejectUnsupportedModality(w, string(provider), "stt") {
		return
	}

	bifrostReq := bifrostTranscriptionFromMultipart(parsed, provider, effectiveModel)

	h.dispatchTranscription(w, r, bifrostReq, parsed.Model, effectiveModel, provider)
}

// transcriptionJSON handles the JSON fallback: `{"model": "...", "provider": "..."}`
// with file already uploaded elsewhere (internal-only convention).
func (h *ModalityHandler) transcriptionJSON(w http.ResponseWriter, r *http.Request) {
	body := prepareModalityHandler(w, r)
	if body == nil {
		return
	}

	var meta transcriptionRequest
	if err := json.Unmarshal(body, &meta); err != nil {
		writeJSONError(w, http.StatusBadRequest, errInvalidJSON)
		return
	}
	if meta.Model == "" {
		writeJSONError(w, http.StatusBadRequest, errModelRequired)
		return
	}

	if meta.Model == googlecloud.STTModel {
		googleTranscription(w, r, body, h.googleAudio, h.bh)
		return
	}

	effectiveModel := aliasTranscriptionModel(meta.Model)
	provider := resolveModalityProvider(meta.Provider, effectiveModel, "transcription")

	if rejectUnsupportedModality(w, string(provider), "stt") {
		return
	}

	bifrostReq := &schemas.BifrostTranscriptionRequest{
		Provider:       provider,
		Model:          effectiveModel,
		RawRequestBody: body,
	}
	h.dispatchTranscription(w, r, bifrostReq, meta.Model, effectiveModel, provider)
}

// dispatchTranscription is the shared tail end: call Bifrost, log, respond.
func (h *ModalityHandler) dispatchTranscription(
	w http.ResponseWriter, r *http.Request,
	bifrostReq *schemas.BifrostTranscriptionRequest,
	requestedModel, effectiveModel string,
	provider schemas.ModelProvider,
) {
	byokCred, err := h.applyModalityBYOK(r, string(provider))
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "BYOK resolver error")
		return
	}
	ctx := newBifrostContext(r, 120*time.Second)
	applyModalityDirectKey(ctx, byokCred)
	start := time.Now()
	cid := clientIDFromRequest(r)

	resp, bifrostErr := h.bh.CallTranscription(ctx, bifrostReq)
	latencyMs := int(time.Since(start).Milliseconds())

	if bifrostErr != nil {
		h.bh.HandleModalityError(w, r, bifrostErr, buildModalityContext(cid, requestedModel, effectiveModel, provider, latencyMs, "transcription", "stt"))
		return
	}

	h.bh.LogModality(r, buildModalityContext(cid, requestedModel, effectiveModel, provider, latencyMs, "transcription", "stt"), "")
	writeModalityBYOKHeaders(w, string(provider), byokCred)
	_ = h.bh.WriteJSONResponse(w, string(provider), resp)
}

// Embedding handles POST /v1/embeddings — text embeddings via Bifrost.
func (h *ModalityHandler) Embedding(w http.ResponseWriter, r *http.Request) {
	body := prepareModalityHandler(w, r)
	if body == nil {
		return
	}

	var meta embeddingRequest
	if err := json.Unmarshal(body, &meta); err != nil {
		writeJSONError(w, http.StatusBadRequest, errInvalidJSON)
		return
	}
	if meta.Model == "" {
		writeJSONError(w, http.StatusBadRequest, errModelRequired)
		return
	}
	embeddingInput, err := parseEmbeddingInput(meta.Input)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	provider := resolveModalityProvider(meta.Provider, meta.Model, "embedding")

	if rejectUnsupportedModality(w, string(provider), "embeddings") {
		return
	}

	effectiveModel := upstreamEmbeddingModel(meta.Model)
	bifrostReq := &schemas.BifrostEmbeddingRequest{
		Provider: provider,
		Model:    effectiveModel,
		Input:    embeddingInput,
	}
	applyEmbeddingParams(bifrostReq, meta.EncodingFormat, meta.Dimensions)

	ctx := newNativeBifrostContext(r, 30*time.Second)
	start := time.Now()
	cid := clientIDFromRequest(r)

	resp, bifrostErr := h.bh.CallEmbedding(ctx, bifrostReq)
	latencyMs := int(time.Since(start).Milliseconds())

	if bifrostErr != nil {
		h.bh.HandleModalityError(w, r, bifrostErr, buildModalityContext(cid, meta.Model, effectiveModel, provider, latencyMs, "embedding", "embedding"))
		return
	}

	h.bh.LogModality(r, buildModalityContext(cid, meta.Model, resp.Model, provider, latencyMs, "embedding", "embedding"), "")
	_ = h.bh.WriteJSONResponse(w, string(provider), resp)
}

// ImageGeneration handles POST /v1/images/generations.
// Gemini models use native generateContent API; others go through Bifrost.
func (h *ModalityHandler) ImageGeneration(w http.ResponseWriter, r *http.Request) {
	body := prepareModalityHandler(w, r)
	if body == nil {
		return
	}

	var meta imageGenRequest
	if err := json.Unmarshal(body, &meta); err != nil {
		writeJSONError(w, http.StatusBadRequest, errInvalidJSON)
		return
	}
	if meta.Model == "" {
		writeJSONError(w, http.StatusBadRequest, errModelRequired)
		return
	}

	// Gemini models: native generateContent path
	if strings.HasPrefix(meta.Model, "gemini-") {
		geminiImageGeneration(w, r, &meta, h.bh)
		return
	}
	// MiniMax image-01 family: native /v1/image_generation
	if imageMatchesMinimax(meta.Model) {
		minimaxImageGeneration(w, r, body, h.minimaxMedia, h.bh)
		return
	}

	// All other models: Bifrost path (OpenAI/DALL-E)
	provider := resolveModalityProvider(meta.Provider, meta.Model, "image_generation")

	if rejectUnsupportedModality(w, string(provider), "image_generation") {
		return
	}

	byokCred, err := h.applyModalityBYOK(r, string(provider))
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "BYOK resolver error")
		return
	}

	bifrostReq := &schemas.BifrostImageGenerationRequest{
		Provider:       provider,
		Model:          meta.Model,
		RawRequestBody: body,
	}

	ctx := newBifrostContext(r, 120*time.Second)
	applyModalityDirectKey(ctx, byokCred)
	start := time.Now()
	cid := clientIDFromRequest(r)

	resp, bifrostErr := h.bh.CallImageGeneration(ctx, bifrostReq)
	latencyMs := int(time.Since(start).Milliseconds())

	if bifrostErr != nil {
		// resp may be nil when the upstream call fails; use meta.Model (the
		// requested model) as the actual-model field to avoid a nil dereference.
		h.bh.HandleModalityError(w, r, bifrostErr, buildModalityContext(cid, meta.Model, meta.Model, provider, latencyMs, "image_generation", "image"))
		return
	}

	h.bh.LogModality(r, buildModalityContext(cid, meta.Model, resp.Model, provider, latencyMs, "image_generation", "image"), "")
	writeModalityBYOKHeaders(w, string(provider), byokCred)
	_ = h.bh.WriteJSONResponse(w, string(provider), resp)
}

// buildModalityContext constructs a ModalityContext from common parameters.
func buildModalityContext(cid, modelRequested, modelActual string, provider schemas.ModelProvider, latencyMs int, operation, modality string) ModalityContext {
	return ModalityContext{
		ClientID:       cid,
		ModelRequested: modelRequested,
		ModelActual:    modelActual,
		Provider:       string(provider),
		LatencyMs:      latencyMs,
		Operation:      operation,
		Modality:       modality,
	}
}

func newBifrostContext(r *http.Request, timeout time.Duration) *schemas.BifrostContext {
	ctx := schemas.NewBifrostContext(r.Context(), time.Now().Add(timeout))
	ctx.SetValue(schemas.BifrostContextKeyUseRawRequestBody, true)
	return ctx
}

// newNativeBifrostContext builds the same context without the UseRawRequestBody
// flag — for calls where the handler already populated the typed Input/Params
// on the request struct and must not have Bifrost prefer a nil raw body.
func newNativeBifrostContext(r *http.Request, timeout time.Duration) *schemas.BifrostContext {
	return schemas.NewBifrostContext(r.Context(), time.Now().Add(timeout))
}

// applySpeechParams populates optional speech parameters when at least one is set.
func applySpeechParams(req *schemas.BifrostSpeechRequest, voice, responseFormat string, speed *float64, instructions string) {
	if voice == "" && responseFormat == "" && speed == nil && instructions == "" {
		return
	}
	params := &schemas.SpeechParameters{}
	if voice != "" {
		params.VoiceConfig = &schemas.SpeechVoiceInput{Voice: &voice}
	}
	if responseFormat != "" {
		params.ResponseFormat = responseFormat
	}
	if speed != nil {
		params.Speed = speed
	}
	if instructions != "" {
		params.Instructions = instructions
	}
	req.Params = params
}

func parseEmbeddingInput(raw json.RawMessage) (*schemas.EmbeddingInput, error) {
	if len(raw) == 0 {
		return nil, jsonError("input is required")
	}
	if strings.TrimSpace(string(raw)) == "null" {
		return nil, jsonError("unsupported embedding input type")
	}
	var input schemas.EmbeddingInput
	if err := json.Unmarshal(raw, &input); err != nil {
		return nil, jsonError("unsupported embedding input type")
	}
	if !hasEmbeddingInputValue(&input) {
		return nil, jsonError("unsupported embedding input type")
	}
	return &input, nil
}

func hasEmbeddingInputValue(input *schemas.EmbeddingInput) bool {
	return input != nil && ((input.Text != nil && *input.Text != "") || hasNonEmptyString(input.Texts) || len(input.Embedding) > 0 || len(input.Embeddings) > 0)
}

func hasNonEmptyString(values []string) bool {
	for _, value := range values {
		if value != "" {
			return true
		}
	}
	return false
}

func applyEmbeddingParams(req *schemas.BifrostEmbeddingRequest, encodingFormat string, dimensions *int) {
	if encodingFormat == "" && dimensions == nil {
		return
	}
	req.Params = &schemas.EmbeddingParameters{
		Dimensions: dimensions,
	}
	if encodingFormat != "" {
		req.Params.EncodingFormat = &encodingFormat
	}
}

type jsonError string

func (e jsonError) Error() string { return string(e) }

// SECTION: BYOK wiring for modality handlers (EVO-18)

// ModalityBYOKResolver is the interface ModalityHandler uses to resolve BYOK credentials.
// *byok.Resolver satisfies this via an adapter — see SetBYOKResolver.
type ModalityBYOKResolver interface {
	// ResolveForModality returns the BYOK credential for the given clientID+provider pair.
	// Returns (nil, nil) when no binding exists — caller keeps default routing.
	// ctx should be the request context so cancellation propagates to the store.
	ResolveForModality(ctx context.Context, clientID, provider string) (*ModalityBYOKCred, error)
}

// ModalityBYOKCred holds a resolved BYOK credential for modality requests.
type ModalityBYOKCred struct {
	APIKey string
	Owner  string
}

// SetBYOKResolver attaches a BYOK credential resolver for per-client API key override.
// Accepts any ModalityBYOKResolver — use NewModalityBYOKResolverAdapter to wrap *byok.Resolver.
func (h *ModalityHandler) SetBYOKResolver(r ModalityBYOKResolver) {
	h.byokResolver = r
}

// applyModalityBYOK resolves the client's BYOK credential for the given provider.
// Returns (nil, nil) when no binding exists so callers keep gateway-key behavior.
func (h *ModalityHandler) applyModalityBYOK(r *http.Request, provider string) (*ModalityBYOKCred, error) {
	if h.byokResolver == nil {
		return nil, nil
	}
	cid := clientIDFromRequest(r)
	if _, ok := auth.ClientFromContext(r.Context()); ok && cid == "" {
		return nil, nil
	}
	cred, err := h.byokResolver.ResolveForModality(r.Context(), cid, provider)
	if err != nil {
		log.Printf("[byok] modality resolver error client=%s provider=%s: %v", cid, provider, err)
		return nil, err
	}
	return cred, nil
}

func applyModalityDirectKey(ctx *schemas.BifrostContext, cred *ModalityBYOKCred) {
	if ctx == nil || cred == nil || cred.APIKey == "" {
		return
	}
	// Bifrost's EnvVar wrapper also accepts literal BYOK secrets; when the
	// value is not encoded as an env ref, EnvVar.GetValue() returns it directly.
	ctx.SetValue(schemas.BifrostContextKeyDirectKey, schemas.Key{Value: *schemas.NewEnvVar(cred.APIKey)})
}

func writeModalityBYOKHeaders(w http.ResponseWriter, provider string, cred *ModalityBYOKCred) {
	if cred == nil || cred.APIKey == "" {
		return
	}
	w.Header().Set("X-BYOK", provider)
	w.Header().Set("X-BYOK-Owner", cred.Owner)
}

// SECTION: BYOK adapter — bridges *byok.Resolver to ModalityBYOKResolver (EVO-18)

// modalityBYOKResolverAdapter wraps the byok package's Resolver so it satisfies
// ModalityBYOKResolver without importing byok into this package.
// Constructed via NewModalityBYOKResolverAdapter in the byok package or main.
type modalityBYOKResolverAdapter struct {
	resolve func(ctx context.Context, clientID, provider string) (apiKey, owner string, err error)
}

// ResolveForModality implements ModalityBYOKResolver.
func (a *modalityBYOKResolverAdapter) ResolveForModality(ctx context.Context, clientID, provider string) (*ModalityBYOKCred, error) {
	apiKey, owner, err := a.resolve(ctx, clientID, provider)
	if err != nil || apiKey == "" {
		return nil, err
	}
	return &ModalityBYOKCred{APIKey: apiKey, Owner: owner}, nil
}

// NewModalityBYOKAdapter creates a ModalityBYOKResolver from a resolve function.
// Usage in main.go:
//
//	modality.SetBYOKResolver(handlers.NewModalityBYOKAdapter(func(ctx context.Context, cid, prov string) (string, string, error) {
//	    cred, err := byokResolver.Resolve(ctx, cid, prov)
//	    if err != nil || cred == nil { return "", "", err }
//	    return cred.APIKey, cred.Owner, nil
//	}))
func NewModalityBYOKAdapter(fn func(ctx context.Context, clientID, provider string) (apiKey, owner string, err error)) ModalityBYOKResolver {
	return &modalityBYOKResolverAdapter{resolve: fn}
}
