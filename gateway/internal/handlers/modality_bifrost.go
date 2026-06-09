package handlers

import (
	"encoding/json"
	"net/http"
	"reflect"

	"github.com/maximhq/bifrost/core/schemas"

	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/usage"
)

// SECTION: Bifrost call helper — consolidates shared call + logging patterns

// Logger captures the interface needed for usage logging.
// *usage.Logger satisfies this interface.
type Logger interface {
	Log(entry *models.UsageLog)
}

// bifrostGateway captures the subset of *bifrost.Bifrost methods used by BifrostHelper.
// *bifrost.Bifrost satisfies this interface implicitly.
type bifrostGateway interface {
	SpeechRequest(ctx *schemas.BifrostContext, req *schemas.BifrostSpeechRequest) (*schemas.BifrostSpeechResponse, *schemas.BifrostError)
	TranscriptionRequest(ctx *schemas.BifrostContext, req *schemas.BifrostTranscriptionRequest) (*schemas.BifrostTranscriptionResponse, *schemas.BifrostError)
	EmbeddingRequest(ctx *schemas.BifrostContext, req *schemas.BifrostEmbeddingRequest) (*schemas.BifrostEmbeddingResponse, *schemas.BifrostError)
	ImageGenerationRequest(ctx *schemas.BifrostContext, req *schemas.BifrostImageGenerationRequest) (*schemas.BifrostImageGenerationResponse, *schemas.BifrostError)
}

// BifrostHelper encapsulates shared logic for making Bifrost modality requests.
// Eliminates duplicated error extraction and response header writing that was
// repeated identically across Speech/Transcription/Embedding/ImageGeneration.
type BifrostHelper struct {
	gateway bifrostGateway
	logger  Logger
}

// NewBifrostHelper creates a BifrostHelper with the given gateway and logger.
// The gateway argument must satisfy the bifrostGateway interface
// (*bifrost.Bifrost satisfies this interface implicitly).
func NewBifrostHelper(gw bifrostGateway, logger Logger) *BifrostHelper {
	return &BifrostHelper{gateway: gw, logger: logger}
}

// SECTION: Typed Bifrost call methods

// CallSpeech forwards a TTS request to Bifrost.
func (h *BifrostHelper) CallSpeech(ctx *schemas.BifrostContext, req *schemas.BifrostSpeechRequest) ([]byte, *schemas.BifrostError) {
	if h.gateway == nil {
		return nil, &schemas.BifrostError{Error: &schemas.ErrorField{Message: "gateway is nil"}}
	}
	resp, bifrostErr := h.gateway.SpeechRequest(ctx, req)
	if bifrostErr != nil {
		return nil, bifrostErr
	}
	return resp.Audio, nil
}

// CallTranscription forwards an STT request to Bifrost.
func (h *BifrostHelper) CallTranscription(ctx *schemas.BifrostContext, req *schemas.BifrostTranscriptionRequest) (*schemas.BifrostTranscriptionResponse, *schemas.BifrostError) {
	if h.gateway == nil {
		return nil, &schemas.BifrostError{Error: &schemas.ErrorField{Message: "gateway is nil"}}
	}
	return h.gateway.TranscriptionRequest(ctx, req)
}

// CallEmbedding forwards an embeddings request to Bifrost.
func (h *BifrostHelper) CallEmbedding(ctx *schemas.BifrostContext, req *schemas.BifrostEmbeddingRequest) (*schemas.BifrostEmbeddingResponse, *schemas.BifrostError) {
	if h.gateway == nil {
		return nil, &schemas.BifrostError{Error: &schemas.ErrorField{Message: "gateway is nil"}}
	}
	return h.gateway.EmbeddingRequest(ctx, req)
}

// CallImageGeneration forwards an image generation request to Bifrost.
func (h *BifrostHelper) CallImageGeneration(ctx *schemas.BifrostContext, req *schemas.BifrostImageGenerationRequest) (*schemas.BifrostImageGenerationResponse, *schemas.BifrostError) {
	if h.gateway == nil {
		return nil, &schemas.BifrostError{Error: &schemas.ErrorField{Message: "gateway is nil"}}
	}
	return h.gateway.ImageGenerationRequest(ctx, req)
}

// SECTION: Error extraction helper

// ModalityContext groups parameters for modality error handling and logging.
type ModalityContext struct {
	ClientID       string
	ModelRequested string
	ModelActual    string
	Provider       string
	LatencyMs      int
	Operation      string
	Modality       string
}

// ExtractErrorMsg safely extracts the user-facing message from a BifrostError.
func (h *BifrostHelper) ExtractErrorMsg(bifrostErr *schemas.BifrostError) string {
	if bifrostErr == nil || bifrostErr.Error == nil {
		return ""
	}
	return bifrostErr.Error.Message
}

// HandleModalityError extracts the error message, logs the failed modality call,
// and writes the Bifrost error to the response.
// Returns nothing (caller must return after calling this).
// Eliminates the duplicated error-handling block that was S1192-identical across
// Speech, Transcription, Embedding, and ImageGeneration.
func (h *BifrostHelper) HandleModalityError(w http.ResponseWriter, r *http.Request, bifrostErr *schemas.BifrostError, ctx ModalityContext) {
	errMsg := h.ExtractErrorMsg(bifrostErr)
	h.LogModality(r, ctx, errMsg)
	writeBifrostError(w, bifrostErr)
}

// SECTION: Response helpers

// WriteSpeechResponse writes audio bytes to the response with standard headers.
// Returns an error if writing fails (e.g., client disconnect).
func (h *BifrostHelper) WriteSpeechResponse(w http.ResponseWriter, audio []byte, provider string) error {
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("X-Provider-Used", string(provider))
	_, err := w.Write(audio)
	return err
}

// WriteJSONResponse encodes val as JSON and writes it with standard headers.
// Returns an error if encoding or writing fails (e.g., client disconnect).
func (h *BifrostHelper) WriteJSONResponse(w http.ResponseWriter, provider string, val interface{}) error {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Provider-Used", string(provider))
	return json.NewEncoder(w).Encode(val)
}

// SECTION: Usage logging

// LogModality logs a non-chat modality request to the usage logger.
func (h *BifrostHelper) LogModality(r *http.Request, ctx ModalityContext, errMsg string) {
	if h.logger == nil || reflect.ValueOf(h.logger).IsNil() {
		return
	}

	requestID := requestIDFromContext(r.Context())
	statusCode := 200
	if errMsg != "" {
		statusCode = 502
	}

	h.logger.Log(&models.UsageLog{
		RequestID:               requestID,
		RootRequestID:           requestID,
		ChainID:                 requestID,
		ClientID:                ctx.ClientID,
		RoutedProvider:          ctx.Provider,
		ProviderUsed:            ctx.Provider,
		ModelRequested:          ctx.ModelRequested,
		ModelActual:             ctx.ModelActual,
		Operation:               ctx.Operation,
		Modality:                ctx.Modality,
		IntegrationPath:         "bifrost_api",
		IsPaid:                  usage.IsPaidProvider(ctx.Provider),
		LatencyMs:               ctx.LatencyMs,
		StatusCode:              statusCode,
		ErrorMessage:            errMsg,
		BillingMode:             models.DeriveBillingMode(ctx.Provider),
		CostTruthSource:         models.DeriveCostTruthSource(ctx.Provider),
		ObservabilityConfidence: models.DeriveObservabilityConfidence(ctx.Provider),
	})
}

// SECTION: TTS response_format → Content-Type mapping (EVO-18)

// ttsContentTypeForFormat maps an OpenAI TTS response_format value to the
// appropriate HTTP Content-Type. Defaults to audio/mpeg for empty or unknown values.
func ttsContentTypeForFormat(format string) string {
	switch format {
	case "opus":
		return "audio/ogg"
	case "aac":
		return "audio/aac"
	case "flac":
		return "audio/flac"
	case "wav":
		return "audio/wav"
	case "pcm":
		return "audio/pcm"
	default: // "mp3", "", or unknown
		return "audio/mpeg"
	}
}

// WriteSpeechResponseWithFormat writes audio bytes with the Content-Type derived
// from the OpenAI response_format field. Use this instead of WriteSpeechResponse
// when the caller knows the requested format.
func (h *BifrostHelper) WriteSpeechResponseWithFormat(w http.ResponseWriter, audio []byte, provider, responseFormat string) error {
	w.Header().Set("Content-Type", ttsContentTypeForFormat(responseFormat))
	w.Header().Set("X-Provider-Used", provider)
	_, err := w.Write(audio)
	return err
}
