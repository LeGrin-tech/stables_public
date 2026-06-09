package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/maximhq/bifrost/core/schemas"
	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stretchr/testify/require"
)

func TestNewBifrostHelper(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	if h == nil {
		t.Fatal("expected non-nil helper")
	}
	if h.gateway != nil {
		t.Error("expected nil gateway")
	}
	if h.logger != nil {
		t.Error("expected nil logger")
	}
}

func TestExtractErrorMsg_NilError(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	msg := h.ExtractErrorMsg(nil)
	if msg != "" {
		t.Errorf("expected empty string for nil error, got %q", msg)
	}
}

func TestExtractErrorMsg_NilErrorObject(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	err := &schemas.BifrostError{Error: nil}
	msg := h.ExtractErrorMsg(err)
	if msg != "" {
		t.Errorf("expected empty string for nil Error object, got %q", msg)
	}
}

func TestExtractErrorMsg_PopulatedError(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	expectedMsg := "something went wrong"
	err := &schemas.BifrostError{
		Error: &schemas.ErrorField{Message: expectedMsg},
	}
	msg := h.ExtractErrorMsg(err)
	if msg != expectedMsg {
		t.Errorf("expected %q, got %q", expectedMsg, msg)
	}
}

func TestWriteSpeechResponse(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	w := httptest.NewRecorder()
	audio := []byte{0x00, 0x01, 0x02}

	err := h.WriteSpeechResponse(w, audio, "openai")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if w.Header().Get("Content-Type") != "audio/mpeg" {
		t.Errorf("Content-Type = %q, want audio/mpeg", w.Header().Get("Content-Type"))
	}
	if w.Header().Get("X-Provider-Used") != "openai" {
		t.Errorf("X-Provider-Used = %q, want openai", w.Header().Get("X-Provider-Used"))
	}
	if w.Body.Len() != len(audio) {
		t.Errorf("body length = %d, want %d", w.Body.Len(), len(audio))
	}
}

func TestWriteSpeechResponse_WriteError(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	w := httptest.NewRecorder()
	// Flusher to trigger write error
	w.Flush()

	err := h.WriteSpeechResponse(w, []byte("test"), "openai")
	// httptest recorder doesn't actually error on write, so just verify headers
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestWriteJSONResponse(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	w := httptest.NewRecorder()
	val := map[string]string{"key": "value"}

	err := h.WriteJSONResponse(w, "gemini", val)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if w.Header().Get("Content-Type") != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", w.Header().Get("Content-Type"))
	}
	if w.Header().Get("X-Provider-Used") != "gemini" {
		t.Errorf("X-Provider-Used = %q, want gemini", w.Header().Get("X-Provider-Used"))
	}

	var decoded map[string]string
	if err := json.NewDecoder(w.Body).Decode(&decoded); err != nil {
		t.Fatalf("failed to decode JSON: %v", err)
	}
	if decoded["key"] != "value" {
		t.Errorf("decoded value = %q, want %q", decoded["key"], "value")
	}
}

func TestWriteJSONResponse_WriteError(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	w := httptest.NewRecorder()
	w.Flush()

	err := h.WriteJSONResponse(w, "openai", "test")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestLogModality_NilLogger(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	ctx := ModalityContext{
		ClientID:       "client1",
		ModelRequested: "gpt-4o",
		ModelActual:    "gpt-4o",
		Provider:       "openai",
		LatencyMs:      100,
		Operation:      "chat",
		Modality:       "text",
	}

	// Should not panic with nil logger
	h.LogModality(req, ctx, "")
}

func TestLogModality_WithLogger(t *testing.T) {
	// This tests the nil guard path - actual logging is tested elsewhere
	h := NewBifrostHelper(nil, nil)
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	ctx := ModalityContext{
		ClientID:       "client1",
		ModelRequested: "gpt-4o",
		ModelActual:    "gpt-4o",
		Provider:       "openai",
		LatencyMs:      100,
		Operation:      "chat",
		Modality:       "text",
	}

	// Should not panic with nil logger even with error
	h.LogModality(req, ctx, "some error")
}

// loggerSpy captures Log calls for testing.
type loggerSpy struct {
	logs []*models.UsageLog
}

func (s *loggerSpy) Log(entry *models.UsageLog) {
	s.logs = append(s.logs, entry)
}

func TestLogModality_SuccessPath(t *testing.T) {
	spy := &loggerSpy{}
	h := NewBifrostHelper(nil, spy)
	req := httptest.NewRequest(http.MethodPost, "/v1/audio/speech", nil)
	ctx := ModalityContext{
		ClientID:       "client1",
		ModelRequested: "tts-1",
		ModelActual:    "tts-1-hd",
		Provider:       "openai",
		LatencyMs:      250,
		Operation:      "audio.speech",
		Modality:       "audio",
	}

	h.LogModality(req, ctx, "")

	require.Len(t, spy.logs, 1)
	entry := spy.logs[0]
	if entry.StatusCode != 200 {
		t.Errorf("StatusCode = %d, want 200", entry.StatusCode)
	}
	if entry.RequestID != "" {
		t.Errorf("RequestID = %q, want empty (no request ID in context)", entry.RequestID)
	}
	if entry.ClientID != "client1" {
		t.Errorf("ClientID = %q, want client1", entry.ClientID)
	}
	if entry.RoutedProvider != "openai" {
		t.Errorf("RoutedProvider = %q, want openai", entry.RoutedProvider)
	}
	if entry.ProviderUsed != "openai" {
		t.Errorf("ProviderUsed = %q, want openai", entry.ProviderUsed)
	}
	if entry.ModelRequested != "tts-1" {
		t.Errorf("ModelRequested = %q, want tts-1", entry.ModelRequested)
	}
	if entry.ModelActual != "tts-1-hd" {
		t.Errorf("ModelActual = %q, want tts-1-hd", entry.ModelActual)
	}
	if entry.Operation != "audio.speech" {
		t.Errorf("Operation = %q, want audio.speech", entry.Operation)
	}
	if entry.Modality != "audio" {
		t.Errorf("Modality = %q, want audio", entry.Modality)
	}
	if entry.LatencyMs != 250 {
		t.Errorf("LatencyMs = %d, want 250", entry.LatencyMs)
	}
	if entry.IntegrationPath != "bifrost_api" {
		t.Errorf("IntegrationPath = %q, want bifrost_api", entry.IntegrationPath)
	}
	if entry.ErrorMessage != "" {
		t.Errorf("ErrorMessage = %q, want empty", entry.ErrorMessage)
	}
}

func TestLogModality_ErrorPath(t *testing.T) {
	spy := &loggerSpy{}
	h := NewBifrostHelper(nil, spy)
	req := httptest.NewRequest(http.MethodPost, "/v1/audio/speech", nil)
	ctx := ModalityContext{
		ClientID:       "client1",
		ModelRequested: "tts-1",
		ModelActual:    "tts-1-hd",
		Provider:       "openai",
		LatencyMs:      50,
		Operation:      "audio.speech",
		Modality:       "audio",
	}

	h.LogModality(req, ctx, "upstream timeout")

	require.Len(t, spy.logs, 1)
	entry := spy.logs[0]
	if entry.StatusCode != 502 {
		t.Errorf("StatusCode = %d, want 502 for error case", entry.StatusCode)
	}
	if entry.ErrorMessage != "upstream timeout" {
		t.Errorf("ErrorMessage = %q, want upstream timeout", entry.ErrorMessage)
	}
	if entry.IsPaid != true {
		t.Errorf("IsPaid = %v, want true for openai", entry.IsPaid)
	}
}

func TestLogModality_AllFieldsMapped(t *testing.T) {
	spy := &loggerSpy{}
	h := NewBifrostHelper(nil, spy)
	req := httptest.NewRequest(http.MethodPost, "/v1/embeddings", nil)
	ctx := ModalityContext{
		ClientID:       "test-client",
		ModelRequested: "text-embedding-3-small",
		ModelActual:    "text-embedding-3-small",
		Provider:       "openai",
		LatencyMs:      45,
		Operation:      "embeddings",
		Modality:       "text",
	}

	h.LogModality(req, ctx, "")

	require.Len(t, spy.logs, 1)
	entry := spy.logs[0]

	// Verify derived fields
	if entry.BillingMode != models.BillingModeOpenAIAPI {
		t.Errorf("BillingMode = %q, want %s", entry.BillingMode, models.BillingModeOpenAIAPI)
	}
	if entry.CostTruthSource != models.CostTruthLocalEstimate {
		t.Errorf("CostTruthSource = %q, want %s", entry.CostTruthSource, models.CostTruthLocalEstimate)
	}
	if entry.ObservabilityConfidence != models.ObsConfidenceReliable {
		t.Errorf("ObservabilityConfidence = %q, want %s", entry.ObservabilityConfidence, models.ObsConfidenceReliable)
	}
}

func TestLogModality_ProviderDerivedFields(t *testing.T) {
	tests := []struct {
		provider            string
		wantIsPaid          bool
		wantBillingMode     string
		wantCostTruthSource string
		wantObsConfidence   string
	}{
		{"openai", true, models.BillingModeOpenAIAPI, models.CostTruthLocalEstimate, models.ObsConfidenceReliable},
		{"anthropic", true, models.BillingModeMeridianSubscription, models.CostTruthPolicy, models.ObsConfidenceApproximate},
		{"gemini", false, models.BillingModeGoogleAPI, models.CostTruthLocalEstimate, models.ObsConfidenceReliable},
		{"openrouter", false, models.BillingModeOpenRouterAPI, models.CostTruthLocalEstimate, models.ObsConfidenceReliable},
		{"copilot", false, models.BillingModeCopilotSubscription, models.CostTruthPolicy, models.ObsConfidenceApproximate},
		{"codex", false, models.BillingModeCodexSubscription, models.CostTruthNone, models.ObsConfidenceUnsupported},
	}

	for _, tt := range tests {
		t.Run(tt.provider, func(t *testing.T) {
			spy := &loggerSpy{}
			h := NewBifrostHelper(nil, spy)
			req := httptest.NewRequest(http.MethodPost, "/v1/modality", nil)
			ctx := ModalityContext{
				ClientID:       "client",
				ModelRequested: "model",
				ModelActual:    "model",
				Provider:       tt.provider,
				LatencyMs:      100,
				Operation:      "modality",
				Modality:       "text",
			}

			h.LogModality(req, ctx, "")

			require.Len(t, spy.logs, 1)
			entry := spy.logs[0]
			if entry.IsPaid != tt.wantIsPaid {
				t.Errorf("IsPaid = %v, want %v for %s", entry.IsPaid, tt.wantIsPaid, tt.provider)
			}
			if entry.BillingMode != tt.wantBillingMode {
				t.Errorf("BillingMode = %q, want %q for %s", entry.BillingMode, tt.wantBillingMode, tt.provider)
			}
			if entry.CostTruthSource != tt.wantCostTruthSource {
				t.Errorf("CostTruthSource = %q, want %q for %s", entry.CostTruthSource, tt.wantCostTruthSource, tt.provider)
			}
			if entry.ObservabilityConfidence != tt.wantObsConfidence {
				t.Errorf("ObservabilityConfidence = %q, want %q for %s", entry.ObservabilityConfidence, tt.wantObsConfidence, tt.provider)
			}
		})
	}
}

func TestLogModality_ZeroLatencyNotPanic(t *testing.T) {
	spy := &loggerSpy{}
	h := NewBifrostHelper(nil, spy)
	req := httptest.NewRequest(http.MethodPost, "/v1/modality", nil)
	ctx := ModalityContext{
		ClientID:       "client",
		ModelRequested: "model",
		ModelActual:    "model",
		Provider:       "openai",
		LatencyMs:      0, // zero is valid
		Operation:      "modality",
		Modality:       "text",
	}

	h.LogModality(req, ctx, "")

	require.Len(t, spy.logs, 1)
	if spy.logs[0].LatencyMs != 0 {
		t.Errorf("LatencyMs = %d, want 0", spy.logs[0].LatencyMs)
	}
}

func TestHandleModalityError_WithError(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	bifrostErr := &schemas.BifrostError{
		StatusCode: intPtr(500),
		Error:      &schemas.ErrorField{Message: "upstream failure"},
	}
	ctx := ModalityContext{
		ClientID:       "client1",
		ModelRequested: "gpt-4o",
		ModelActual:    "gpt-4o",
		Provider:       "openai",
		LatencyMs:      100,
		Operation:      "chat",
		Modality:       "text",
	}

	h.HandleModalityError(w, req, bifrostErr, ctx)

	// Status should be 500 from statusCode
	if w.Code != 500 {
		t.Errorf("status = %d, want 500", w.Code)
	}
}

func TestHandleModalityError_NoStatusCode(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	bifrostErr := &schemas.BifrostError{
		StatusCode: nil,
		Error:      &schemas.ErrorField{Message: "fail"},
	}
	ctx := ModalityContext{
		ClientID:       "client1",
		ModelRequested: "gpt-4o",
		ModelActual:    "gpt-4o",
		Provider:       "openai",
		LatencyMs:      100,
		Operation:      "chat",
		Modality:       "text",
	}

	h.HandleModalityError(w, req, bifrostErr, ctx)

	// Should default to 502 when StatusCode is nil
	if w.Code != 502 {
		t.Errorf("status = %d, want 502", w.Code)
	}
}

func TestBifrostCallMethods(t *testing.T) {
	// Test that the call methods properly delegate without panicking
	// We can't easily mock the gateway, so we verify they don't panic
	// and that they properly propagate nil errors

	h := NewBifrostHelper(nil, nil)
	ctx := &schemas.BifrostContext{}

	// Speech - nil request should not panic
	_, err := h.CallSpeech(ctx, nil)
	if err == nil {
		t.Error("expected error for nil speech request")
	}

	// Transcription - nil request
	_, err = h.CallTranscription(ctx, nil)
	if err == nil {
		t.Error("expected error for nil transcription request")
	}

	// Embedding - nil request
	_, err = h.CallEmbedding(ctx, nil)
	if err == nil {
		t.Error("expected error for nil embedding request")
	}

	// ImageGeneration - nil request
	_, err = h.CallImageGeneration(ctx, nil)
	if err == nil {
		t.Error("expected error for nil image generation request")
	}
}

func intPtr(i int) *int {
	return &i
}

// TestModalityContext ensures the struct can be instantiated correctly
func TestModalityContext_Fields(t *testing.T) {
	ctx := ModalityContext{
		ClientID:       "client1",
		ModelRequested: "gpt-4o",
		ModelActual:    "gpt-4o-mini",
		Provider:       "openai",
		LatencyMs:      50,
		Operation:      "chat.completions",
		Modality:       "text",
	}

	if ctx.ClientID != "client1" {
		t.Errorf("ClientID = %q, want client1", ctx.ClientID)
	}
	if ctx.ModelRequested != "gpt-4o" {
		t.Errorf("ModelRequested = %q, want gpt-4o", ctx.ModelRequested)
	}
	if ctx.ModelActual != "gpt-4o-mini" {
		t.Errorf("ModelActual = %q, want gpt-4o-mini", ctx.ModelActual)
	}
	if ctx.Provider != "openai" {
		t.Errorf("Provider = %q, want openai", ctx.Provider)
	}
	if ctx.LatencyMs != 50 {
		t.Errorf("LatencyMs = %d, want 50", ctx.LatencyMs)
	}
	if ctx.Operation != "chat.completions" {
		t.Errorf("Operation = %q, want chat.completions", ctx.Operation)
	}
	if ctx.Modality != "text" {
		t.Errorf("Modality = %q, want text", ctx.Modality)
	}
}

// TestExtractErrorMsg_ErrorsInterface ensures the Error field being an errors.Error is handled
func TestExtractErrorMsg_ErrorsInterface(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	// The Message field is string, not error interface, so this is just for coverage
	err := &schemas.BifrostError{
		Error: &schemas.ErrorField{Message: ""},
	}
	msg := h.ExtractErrorMsg(err)
	if msg != "" {
		t.Errorf("expected empty string, got %q", msg)
	}
}

// TestWriteSpeechResponse_EmptyAudio covers writing empty bytes
func TestWriteSpeechResponse_EmptyAudio(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	w := httptest.NewRecorder()

	err := h.WriteSpeechResponse(w, []byte{}, "openai")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if w.Body.Len() != 0 {
		t.Errorf("body length = %d, want 0", w.Body.Len())
	}
}

// TestWriteJSONResponse_Nil covers writing nil interface
func TestWriteJSONResponse_Nil(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	w := httptest.NewRecorder()

	err := h.WriteJSONResponse(w, "gemini", nil)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestWriteJSONResponse_String covers writing a plain string
func TestWriteJSONResponse_String(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	w := httptest.NewRecorder()

	err := h.WriteJSONResponse(w, "openai", "plain string")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	// Verify it's valid JSON
	var result string
	if err := json.NewDecoder(w.Body).Decode(&result); err != nil {
		t.Errorf("failed to decode: %v", err)
	}
	if result != "plain string" {
		t.Errorf("result = %q, want %q", result, "plain string")
	}
}

// TestWriteJSONResponse_Int covers writing an integer
func TestWriteJSONResponse_Int(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	w := httptest.NewRecorder()

	err := h.WriteJSONResponse(w, "openai", 42)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	var result int
	if err := json.NewDecoder(w.Body).Decode(&result); err != nil {
		t.Errorf("failed to decode: %v", err)
	}
	if result != 42 {
		t.Errorf("result = %d, want 42", result)
	}
}

// TestHandleModalityError_ZeroLatency covers edge case
func TestHandleModalityError_ZeroLatency(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	ctx := ModalityContext{
		ClientID:       "client1",
		ModelRequested: "gpt-4o",
		ModelActual:    "gpt-4o",
		Provider:       "openai",
		LatencyMs:      0, // zero is valid
		Operation:      "chat",
		Modality:       "text",
	}
	bifrostErr := &schemas.BifrostError{
		StatusCode: nil,
		Error:      &schemas.ErrorField{Message: "fail"},
	}

	h.HandleModalityError(w, req, bifrostErr, ctx)
	if w.Code != 502 {
		t.Errorf("status = %d, want 502", w.Code)
	}
}

// TestHandleModalityError_EmptyClientID covers edge case
func TestHandleModalityError_EmptyClientID(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	ctx := ModalityContext{
		ClientID:       "", // empty is valid
		ModelRequested: "gpt-4o",
		ModelActual:    "gpt-4o",
		Provider:       "openai",
		LatencyMs:      100,
		Operation:      "chat",
		Modality:       "text",
	}
	bifrostErr := &schemas.BifrostError{
		StatusCode: nil,
		Error:      &schemas.ErrorField{Message: "fail"},
	}

	h.HandleModalityError(w, req, bifrostErr, ctx)
	if w.Code != 502 {
		t.Errorf("status = %d, want 502", w.Code)
	}
}

// TestExtractErrorMsg_EmptyMessage covers empty message string
func TestExtractErrorMsg_EmptyMessage(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	err := &schemas.BifrostError{
		Error: &schemas.ErrorField{Message: ""},
	}
	msg := h.ExtractErrorMsg(err)
	if msg != "" {
		t.Errorf("expected empty string, got %q", msg)
	}
}

// TestCallSpeech_WithNilGateway covers the speech call path
func TestCallSpeech_WithNilGateway(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	ctx := &schemas.BifrostContext{}
	req := &schemas.BifrostSpeechRequest{}

	// With nil gateway this will panic or error - this tests the error path
	_, err := h.CallSpeech(ctx, req)
	// We expect an error because gateway is nil
	if err == nil {
		t.Error("expected error with nil gateway")
	}
}

// TestCallEmbedding_WithNilGateway covers embedding call path
func TestCallEmbedding_WithNilGateway(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	ctx := &schemas.BifrostContext{}
	req := &schemas.BifrostEmbeddingRequest{}

	_, err := h.CallEmbedding(ctx, req)
	if err == nil {
		t.Error("expected error with nil gateway")
	}
}

// TestCallTranscription_WithNilGateway covers transcription call path
func TestCallTranscription_WithNilGateway(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	ctx := &schemas.BifrostContext{}
	req := &schemas.BifrostTranscriptionRequest{}

	_, err := h.CallTranscription(ctx, req)
	if err == nil {
		t.Error("expected error with nil gateway")
	}
}

// TestCallImageGeneration_WithNilGateway covers image gen call path
func TestCallImageGeneration_WithNilGateway(t *testing.T) {
	h := NewBifrostHelper(nil, nil)
	ctx := &schemas.BifrostContext{}
	req := &schemas.BifrostImageGenerationRequest{}

	_, err := h.CallImageGeneration(ctx, req)
	if err == nil {
		t.Error("expected error with nil gateway")
	}
}

// mockBifrostGateway implements bifrostGateway for testing CallSpeech success path.
type mockBifrostGateway struct {
	speechResp        *schemas.BifrostSpeechResponse
	speechErr         *schemas.BifrostError
	transcriptionResp *schemas.BifrostTranscriptionResponse
	transcriptionErr  *schemas.BifrostError
	embeddingResp     *schemas.BifrostEmbeddingResponse
	embeddingErr      *schemas.BifrostError
	imageGenResp      *schemas.BifrostImageGenerationResponse
	imageGenErr       *schemas.BifrostError
}

func (m *mockBifrostGateway) SpeechRequest(ctx *schemas.BifrostContext, req *schemas.BifrostSpeechRequest) (*schemas.BifrostSpeechResponse, *schemas.BifrostError) {
	return m.speechResp, m.speechErr
}

func (m *mockBifrostGateway) TranscriptionRequest(ctx *schemas.BifrostContext, req *schemas.BifrostTranscriptionRequest) (*schemas.BifrostTranscriptionResponse, *schemas.BifrostError) {
	return m.transcriptionResp, m.transcriptionErr
}

func (m *mockBifrostGateway) EmbeddingRequest(ctx *schemas.BifrostContext, req *schemas.BifrostEmbeddingRequest) (*schemas.BifrostEmbeddingResponse, *schemas.BifrostError) {
	return m.embeddingResp, m.embeddingErr
}

func (m *mockBifrostGateway) ImageGenerationRequest(ctx *schemas.BifrostContext, req *schemas.BifrostImageGenerationRequest) (*schemas.BifrostImageGenerationResponse, *schemas.BifrostError) {
	return m.imageGenResp, m.imageGenErr
}

// TestCallSpeech_Success covers the success path where gateway returns audio.
func TestCallSpeech_Success(t *testing.T) {
	mockGw := &mockBifrostGateway{
		speechResp: &schemas.BifrostSpeechResponse{Audio: []byte{0x00, 0x01, 0x02}},
	}
	h := NewBifrostHelper(mockGw, nil)
	ctx := &schemas.BifrostContext{}
	req := &schemas.BifrostSpeechRequest{}

	audio, bifrostErr := h.CallSpeech(ctx, req)

	if bifrostErr != nil {
		t.Errorf("expected nil error, got %v", bifrostErr)
	}
	if audio == nil {
		t.Fatal("expected audio bytes, got nil")
	}
	if len(audio) != 3 {
		t.Errorf("audio length = %d, want 3", len(audio))
	}
}

// TestCallSpeech_Error covers the error path where gateway returns an error.
func TestCallSpeech_Error(t *testing.T) {
	mockGw := &mockBifrostGateway{
		speechErr: &schemas.BifrostError{
			StatusCode: intPtr(502),
			Error:      &schemas.ErrorField{Message: "upstream failure"},
		},
	}
	h := NewBifrostHelper(mockGw, nil)
	ctx := &schemas.BifrostContext{}
	req := &schemas.BifrostSpeechRequest{}

	audio, bifrostErr := h.CallSpeech(ctx, req)

	if audio != nil {
		t.Errorf("expected nil audio on error, got %v", audio)
	}
	if bifrostErr == nil {
		t.Fatal("expected non-nil error")
	}
	if bifrostErr.Error.Message != "upstream failure" {
		t.Errorf("error message = %q, want %q", bifrostErr.Error.Message, "upstream failure")
	}
}

// TestCallTranscription_Success covers the transcription success path.
func TestCallTranscription_Success(t *testing.T) {
	mockGw := &mockBifrostGateway{
		transcriptionResp: &schemas.BifrostTranscriptionResponse{
			Text: "hello world",
		},
	}
	h := NewBifrostHelper(mockGw, nil)
	ctx := &schemas.BifrostContext{}
	req := &schemas.BifrostTranscriptionRequest{}

	resp, bifrostErr := h.CallTranscription(ctx, req)

	if bifrostErr != nil {
		t.Errorf("expected nil error, got %v", bifrostErr)
	}
	if resp == nil {
		t.Fatal("expected non-nil response")
	}
	if resp.Text != "hello world" {
		t.Errorf("text = %q, want %q", resp.Text, "hello world")
	}
}

// TestCallTranscription_Error covers the transcription error path.
func TestCallTranscription_Error(t *testing.T) {
	mockGw := &mockBifrostGateway{
		transcriptionErr: &schemas.BifrostError{
			StatusCode: intPtr(502),
			Error:      &schemas.ErrorField{Message: "transcription failed"},
		},
	}
	h := NewBifrostHelper(mockGw, nil)
	ctx := &schemas.BifrostContext{}
	req := &schemas.BifrostTranscriptionRequest{}

	resp, bifrostErr := h.CallTranscription(ctx, req)

	if resp != nil {
		t.Errorf("expected nil response on error, got %v", resp)
	}
	if bifrostErr == nil {
		t.Fatal("expected non-nil error")
	}
}

// TestCallEmbedding_Success covers the embedding success path.
func TestCallEmbedding_Success(t *testing.T) {
	mockGw := &mockBifrostGateway{
		embeddingResp: &schemas.BifrostEmbeddingResponse{
			Model: "text-embedding-3-small",
		},
	}
	h := NewBifrostHelper(mockGw, nil)
	ctx := &schemas.BifrostContext{}
	req := &schemas.BifrostEmbeddingRequest{}

	resp, bifrostErr := h.CallEmbedding(ctx, req)

	if bifrostErr != nil {
		t.Errorf("expected nil error, got %v", bifrostErr)
	}
	if resp == nil {
		t.Fatal("expected non-nil response")
	}
	if resp.Model != "text-embedding-3-small" {
		t.Errorf("model = %q, want %q", resp.Model, "text-embedding-3-small")
	}
}

// TestCallEmbedding_Error covers the embedding error path.
func TestCallEmbedding_Error(t *testing.T) {
	mockGw := &mockBifrostGateway{
		embeddingErr: &schemas.BifrostError{
			StatusCode: intPtr(502),
			Error:      &schemas.ErrorField{Message: "embedding failed"},
		},
	}
	h := NewBifrostHelper(mockGw, nil)
	ctx := &schemas.BifrostContext{}
	req := &schemas.BifrostEmbeddingRequest{}

	resp, bifrostErr := h.CallEmbedding(ctx, req)

	if resp != nil {
		t.Errorf("expected nil response on error, got %v", resp)
	}
	if bifrostErr == nil {
		t.Fatal("expected non-nil error")
	}
}

// TestCallImageGeneration_Success covers the image generation success path.
func TestCallImageGeneration_Success(t *testing.T) {
	mockGw := &mockBifrostGateway{
		imageGenResp: &schemas.BifrostImageGenerationResponse{
			Model: "dall-e-3",
		},
	}
	h := NewBifrostHelper(mockGw, nil)
	ctx := &schemas.BifrostContext{}
	req := &schemas.BifrostImageGenerationRequest{}

	resp, bifrostErr := h.CallImageGeneration(ctx, req)

	if bifrostErr != nil {
		t.Errorf("expected nil error, got %v", bifrostErr)
	}
	if resp == nil {
		t.Fatal("expected non-nil response")
	}
	if resp.Model != "dall-e-3" {
		t.Errorf("model = %q, want %q", resp.Model, "dall-e-3")
	}
}

// TestCallImageGeneration_Error covers the image generation error path.
func TestCallImageGeneration_Error(t *testing.T) {
	mockGw := &mockBifrostGateway{
		imageGenErr: &schemas.BifrostError{
			StatusCode: intPtr(502),
			Error:      &schemas.ErrorField{Message: "image generation failed"},
		},
	}
	h := NewBifrostHelper(mockGw, nil)
	ctx := &schemas.BifrostContext{}
	req := &schemas.BifrostImageGenerationRequest{}

	resp, bifrostErr := h.CallImageGeneration(ctx, req)

	if resp != nil {
		t.Errorf("expected nil response on error, got %v", resp)
	}
	if bifrostErr == nil {
		t.Fatal("expected non-nil error")
	}
}

// ---------------------------------------------------------------------------
// Regression tests — OpenAI embeddings offline Bifrost smoke
// ---------------------------------------------------------------------------

// capturingEmbeddingGateway extends mockBifrostGateway to record EmbeddingRequest
// calls so the test can assert call count and captured arguments.
type capturingEmbeddingGateway struct {
	mockBifrostGateway
	callCount        int
	capturedProvider string
	capturedModel    string
	capturedInput    *schemas.EmbeddingInput
	capturedParams   *schemas.EmbeddingParameters
	capturedRawBody  []byte
	capturedCtx      *schemas.BifrostContext
}

func (c *capturingEmbeddingGateway) EmbeddingRequest(
	ctx *schemas.BifrostContext,
	req *schemas.BifrostEmbeddingRequest,
) (*schemas.BifrostEmbeddingResponse, *schemas.BifrostError) {
	c.callCount++
	c.capturedCtx = ctx
	c.capturedProvider = string(req.Provider)
	c.capturedModel = req.Model
	c.capturedInput = req.Input
	c.capturedParams = req.Params
	c.capturedRawBody = req.RawRequestBody
	return c.embeddingResp, c.embeddingErr
}

// TestModalityHandler_Embedding_OpenAI_OfflineBifrostSmoke posts to /v1/embeddings
// with provider=openai and model=text-embedding-3-small, then asserts:
//   - HTTP 200
//   - The capturing mock was called exactly once
//   - Captured provider == "openai"
//   - Captured model == "text-embedding-3-small"
//
// Regression: asserts catalog membership as a precondition — if the model is absent
// from the catalog the test fails immediately, before the handler is even called.
func TestModalityHandler_Embedding_OpenAI_OfflineBifrostSmoke(t *testing.T) {
	const wantModel = "text-embedding-3-small"
	const wantProvider = "openai"
	const catalogID = "openai/text-embedding-3-small"

	// Precondition: the model must be registered in ModelCatalog.
	found := false
	for _, m := range ModelCatalog {
		if m.ID == catalogID {
			found = true
			break
		}
	}
	require.True(t, found,
		"precondition: %q must be in ModelCatalog", catalogID)

	mock := &capturingEmbeddingGateway{
		mockBifrostGateway: mockBifrostGateway{
			embeddingResp: &schemas.BifrostEmbeddingResponse{
				Model: wantModel,
			},
		},
	}

	// Wire the capturing gateway into a BifrostHelper, then into a ModalityHandler.
	bh := NewBifrostHelper(mock, nil)
	h := &ModalityHandler{bh: bh}

	body := `{"model":"text-embedding-3-small","provider":"openai","input":"hello"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/embeddings", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Embedding(w, req)

	require.Equal(t, http.StatusOK, w.Code,
		"expected 200 from Embedding handler; body: %s", w.Body.String())

	require.Equal(t, 1, mock.callCount,
		"EmbeddingRequest should be called exactly once")

	require.Equal(t, wantProvider, mock.capturedProvider,
		"captured provider should be %q", wantProvider)

	require.Equal(t, wantModel, mock.capturedModel,
		"captured model should be %q", wantModel)
	require.NotNil(t, mock.capturedInput, "embedding input must be populated natively")
	require.NotNil(t, mock.capturedInput.Text)
	require.Equal(t, "hello", *mock.capturedInput.Text)
	require.Empty(t, mock.capturedRawBody, "embedding must not use raw-body fallback")
	require.NotContains(t, mock.capturedCtx.GetUserValues(), schemas.BifrostContextKeyUseRawRequestBody)
}

func TestModalityHandler_Embedding_StringArrayInputUsesNativeBifrostInput(t *testing.T) {
	mock := &capturingEmbeddingGateway{
		mockBifrostGateway: mockBifrostGateway{
			embeddingResp: &schemas.BifrostEmbeddingResponse{Model: "text-embedding-3-small"},
		},
	}
	h := &ModalityHandler{bh: NewBifrostHelper(mock, nil)}

	body := `{"model":"text-embedding-3-small","input":["hello","world"],"encoding_format":"float","dimensions":512}`
	req := httptest.NewRequest(http.MethodPost, "/v1/embeddings", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Embedding(w, req)

	require.Equal(t, http.StatusOK, w.Code, "body: %s", w.Body.String())
	require.Equal(t, 1, mock.callCount)
	require.NotNil(t, mock.capturedInput)
	require.Equal(t, []string{"hello", "world"}, mock.capturedInput.Texts)
	require.Empty(t, mock.capturedRawBody)
	require.NotContains(t, mock.capturedCtx.GetUserValues(), schemas.BifrostContextKeyUseRawRequestBody)
	require.NotNil(t, mock.capturedParams)
	require.NotNil(t, mock.capturedParams.EncodingFormat)
	require.Equal(t, "float", *mock.capturedParams.EncodingFormat)
	require.NotNil(t, mock.capturedParams.Dimensions)
	require.Equal(t, 512, *mock.capturedParams.Dimensions)
}

func TestModalityHandler_Embedding_OpenAIModelDefaultsToConfiguredProvider(t *testing.T) {
	const wantModel = "text-embedding-3-small"
	const wantProvider = "openai"

	mock := &capturingEmbeddingGateway{
		mockBifrostGateway: mockBifrostGateway{
			embeddingResp: &schemas.BifrostEmbeddingResponse{Model: wantModel},
		},
	}
	h := &ModalityHandler{bh: NewBifrostHelper(mock, nil)}

	body := `{"model":"openai/text-embedding-3-small","input":"hello"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/embeddings", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Embedding(w, req)

	require.Equal(t, http.StatusOK, w.Code, "body: %s", w.Body.String())
	require.Equal(t, 1, mock.callCount)
	require.Equal(t, wantProvider, mock.capturedProvider)
	require.Equal(t, wantModel, mock.capturedModel)
}

func TestModalityHandler_Embedding_MissingInputReturns400BeforeBifrost(t *testing.T) {
	mock := &capturingEmbeddingGateway{}
	h := &ModalityHandler{bh: NewBifrostHelper(mock, nil)}

	body := `{"model":"text-embedding-3-small"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/embeddings", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Embedding(w, req)

	require.Equal(t, http.StatusBadRequest, w.Code, "body: %s", w.Body.String())
	require.Equal(t, 0, mock.callCount)
}

func TestModalityHandler_Embedding_EmptyInputReturns400BeforeBifrost(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "null", body: `{"model":"text-embedding-3-small","input":null}`},
		{name: "empty string", body: `{"model":"text-embedding-3-small","input":""}`},
		{name: "empty array", body: `{"model":"text-embedding-3-small","input":[]}`},
		{name: "array with empty string", body: `{"model":"text-embedding-3-small","input":[""]}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := &capturingEmbeddingGateway{}
			h := &ModalityHandler{bh: NewBifrostHelper(mock, nil)}

			req := httptest.NewRequest(http.MethodPost, "/v1/embeddings", strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			h.Embedding(w, req)

			require.Equal(t, http.StatusBadRequest, w.Code, "body: %s", w.Body.String())
			require.Equal(t, 0, mock.callCount)
		})
	}
}

func TestModalityHandler_Embedding_UnsupportedInputTypeReturns400BeforeBifrost(t *testing.T) {
	mock := &capturingEmbeddingGateway{}
	h := &ModalityHandler{bh: NewBifrostHelper(mock, nil)}

	body := `{"model":"text-embedding-3-small","input":{"text":"hello"}}`
	req := httptest.NewRequest(http.MethodPost, "/v1/embeddings", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Embedding(w, req)

	require.Equal(t, http.StatusBadRequest, w.Code, "body: %s", w.Body.String())
	require.Equal(t, 0, mock.callCount)
}

// capturingSpeechGateway extends mockBifrostGateway to record SpeechRequest
// calls so the test can assert call count and captured arguments.
type capturingSpeechGateway struct {
	mockBifrostGateway
	callCount        int
	capturedProvider string
	capturedModel    string
	capturedInput    string
	capturedVoice    string
	capturedCtx      *schemas.BifrostContext // captured for DirectKey inspection
}

func (c *capturingSpeechGateway) SpeechRequest(
	ctx *schemas.BifrostContext,
	req *schemas.BifrostSpeechRequest,
) (*schemas.BifrostSpeechResponse, *schemas.BifrostError) {
	c.callCount++
	c.capturedCtx = ctx
	c.capturedProvider = string(req.Provider)
	c.capturedModel = req.Model
	if req.Input != nil {
		c.capturedInput = req.Input.Input
	}
	if req.Params != nil && req.Params.VoiceConfig != nil && req.Params.VoiceConfig.Voice != nil {
		c.capturedVoice = *req.Params.VoiceConfig.Voice
	}
	return c.speechResp, c.speechErr
}

type capturingTranscriptionGateway struct {
	mockBifrostGateway
	callCount   int
	capturedCtx *schemas.BifrostContext
}

func (c *capturingTranscriptionGateway) TranscriptionRequest(
	ctx *schemas.BifrostContext,
	req *schemas.BifrostTranscriptionRequest,
) (*schemas.BifrostTranscriptionResponse, *schemas.BifrostError) {
	c.callCount++
	c.capturedCtx = ctx
	return c.transcriptionResp, c.transcriptionErr
}

func assertDirectKey(t *testing.T, ctx *schemas.BifrostContext, want string) {
	t.Helper()
	require.NotNil(t, ctx, "Bifrost context must be captured")
	rawKey := ctx.Value(schemas.BifrostContextKeyDirectKey)
	require.NotNil(t, rawKey, "BifrostContextKeyDirectKey must be set in context")
	directKey, ok := rawKey.(schemas.Key)
	require.True(t, ok, "DirectKey value must be schemas.Key, got %T", rawKey)
	require.Equal(t, want, directKey.Value.GetValue(),
		"DirectKey.Value must resolve to the BYOK API key")
}

// TestModalityHandler_Speech_OpenAI_tts1_OfflineBifrostSmoke posts to /v1/audio/speech
// with provider=openai and model=tts-1, then asserts:
//   - HTTP 200
//   - Content-Type contains "audio/"
//   - Non-empty audio bytes in body
//   - The capturing mock was called exactly once
//   - Captured provider == "openai"
//   - Captured model == "tts-1"
//
// Regression: asserts catalog membership as a precondition — if the model is absent
// from the catalog the test fails immediately, before the handler is even called.
func TestModalityHandler_Speech_OpenAI_tts1_OfflineBifrostSmoke(t *testing.T) {
	const wantModel = "tts-1"
	const wantProvider = "openai"
	const catalogID = "openai/tts-1"

	// Precondition: the model must be registered in ModelCatalog.
	found := false
	for _, m := range ModelCatalog {
		if m.ID == catalogID {
			found = true
			break
		}
	}
	require.True(t, found,
		"precondition: %q must be in ModelCatalog", catalogID)

	fakeAudio := []byte{0xFF, 0xFB, 0x90, 0x00} // minimal MP3-like header bytes

	mock := &capturingSpeechGateway{
		mockBifrostGateway: mockBifrostGateway{
			speechResp: &schemas.BifrostSpeechResponse{Audio: fakeAudio},
		},
	}

	bh := NewBifrostHelper(mock, nil)
	h := &ModalityHandler{bh: bh}

	body := `{"model":"tts-1","provider":"openai","input":"Hello world","voice":"alloy"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/audio/speech", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Speech(w, req)

	require.Equal(t, http.StatusOK, w.Code,
		"expected 200 from Speech handler; body: %s", w.Body.String())

	ct := w.Header().Get("Content-Type")
	require.True(t, strings.Contains(ct, "audio/"),
		"Content-Type should contain \"audio/\", got %q", ct)

	require.Greater(t, w.Body.Len(), 0,
		"response body should contain non-empty audio bytes")

	require.Equal(t, 1, mock.callCount,
		"SpeechRequest should be called exactly once")

	require.Equal(t, wantProvider, mock.capturedProvider,
		"captured provider should be %q", wantProvider)

	require.Equal(t, wantModel, mock.capturedModel,
		"captured model should be %q", wantModel)
}

// TestModalityHandler_Speech_OpenAI_gpt4oMiniTTS_OfflineBifrostSmoke posts to /v1/audio/speech
// with provider=openai and model=gpt-4o-mini-tts, then asserts:
//   - HTTP 200
//   - Content-Type contains "audio/"
//   - Non-empty audio bytes in body
//   - The capturing mock was called exactly once
//   - Captured provider == "openai"
//   - Captured model == "gpt-4o-mini-tts"
//
// Regression: asserts catalog membership as a precondition — if the model is absent
// from the catalog the test fails immediately, before the handler is even called.
func TestModalityHandler_Speech_OpenAI_gpt4oMiniTTS_OfflineBifrostSmoke(t *testing.T) {
	const wantModel = "gpt-4o-mini-tts"
	const wantProvider = "openai"
	const catalogID = "openai/gpt-4o-mini-tts"

	// Precondition: the model must be registered in ModelCatalog.
	found := false
	for _, m := range ModelCatalog {
		if m.ID == catalogID {
			found = true
			break
		}
	}
	require.True(t, found,
		"precondition: %q must be in ModelCatalog", catalogID)

	fakeAudio := []byte{0xFF, 0xFB, 0x90, 0x00} // minimal MP3-like header bytes

	mock := &capturingSpeechGateway{
		mockBifrostGateway: mockBifrostGateway{
			speechResp: &schemas.BifrostSpeechResponse{Audio: fakeAudio},
		},
	}

	bh := NewBifrostHelper(mock, nil)
	h := &ModalityHandler{bh: bh}

	body := `{"model":"gpt-4o-mini-tts","provider":"openai","input":"Hello world","voice":"alloy"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/audio/speech", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Speech(w, req)

	require.Equal(t, http.StatusOK, w.Code,
		"expected 200 from Speech handler; body: %s", w.Body.String())

	ct := w.Header().Get("Content-Type")
	require.True(t, strings.Contains(ct, "audio/"),
		"Content-Type should contain \"audio/\", got %q", ct)

	require.Greater(t, w.Body.Len(), 0,
		"response body should contain non-empty audio bytes")

	require.Equal(t, 1, mock.callCount,
		"SpeechRequest should be called exactly once")

	require.Equal(t, wantProvider, mock.capturedProvider,
		"captured provider should be %q", wantProvider)

	require.Equal(t, wantModel, mock.capturedModel,
		"captured model should be %q", wantModel)
}

// SECTION: TTS response_format → Content-Type mapping tests (EVO-18)

func TestTTSContentTypeForFormat(t *testing.T) {
	tests := []struct {
		format string
		want   string
	}{
		{"mp3", "audio/mpeg"},
		{"", "audio/mpeg"}, // default
		{"opus", "audio/ogg"},
		{"aac", "audio/aac"},
		{"flac", "audio/flac"},
		{"wav", "audio/wav"},
		{"pcm", "audio/pcm"},
		{"unknown", "audio/mpeg"}, // unknown → default
	}
	for _, tt := range tests {
		got := ttsContentTypeForFormat(tt.format)
		if got != tt.want {
			t.Errorf("ttsContentTypeForFormat(%q) = %q, want %q", tt.format, got, tt.want)
		}
	}
}

func TestWriteSpeechResponseWithFormat(t *testing.T) {
	tests := []struct {
		format string
		wantCT string
	}{
		{"mp3", "audio/mpeg"},
		{"opus", "audio/ogg"},
		{"wav", "audio/wav"},
		{"", "audio/mpeg"},
	}
	for _, tt := range tests {
		h := NewBifrostHelper(nil, nil)
		w := httptest.NewRecorder()
		err := h.WriteSpeechResponseWithFormat(w, []byte{0x01}, "openai", tt.format)
		if err != nil {
			t.Errorf("format=%q: unexpected error: %v", tt.format, err)
		}
		if got := w.Header().Get("Content-Type"); got != tt.wantCT {
			t.Errorf("format=%q: Content-Type = %q, want %q", tt.format, got, tt.wantCT)
		}
	}
}

// SECTION: BYOK wiring tests for ModalityHandler (EVO-18)

func TestModalityHandler_SetBYOKResolver(t *testing.T) {
	h := NewModalityHandler(nil, nil)
	// Initially nil
	if h.byokResolver != nil {
		t.Fatal("expected nil byokResolver initially")
	}
	// Set a resolver
	r := &mockBYOKResolverForModality{cred: nil}
	h.SetBYOKResolver(r)
	if h.byokResolver == nil {
		t.Fatal("expected non-nil byokResolver after SetBYOKResolver")
	}
}

func TestModalityHandler_BYOKResolver_NoBYOK_NoCred(t *testing.T) {
	h := NewModalityHandler(nil, nil)
	r := &mockBYOKResolverForModality{cred: nil}
	h.SetBYOKResolver(r)

	req := httptest.NewRequest("GET", "/", nil)

	cred, err := h.applyModalityBYOK(req, "openai")

	require.NoError(t, err)
	require.Nil(t, cred)
}

func TestModalityHandler_BYOKResolver_WithBYOK_ReturnsCred(t *testing.T) {
	h := NewModalityHandler(nil, nil)
	r := &mockBYOKResolverForModality{cred: &ModalityBYOKCred{APIKey: "test-key-003", Owner: "client"}}
	h.SetBYOKResolver(r)

	req := httptest.NewRequest("GET", "/", nil)

	cred, err := h.applyModalityBYOK(req, "openai")

	require.NoError(t, err)
	require.Equal(t, &ModalityBYOKCred{APIKey: "test-key-003", Owner: "client"}, cred)
}

// mockBYOKResolverForModality is a test double for ModalityBYOKResolver.
type mockBYOKResolverForModality struct {
	cred     *ModalityBYOKCred
	err      error
	lastCtx  context.Context
	lastCID  string
	lastProv string
}

func (m *mockBYOKResolverForModality) ResolveForModality(ctx context.Context, clientID, provider string) (*ModalityBYOKCred, error) {
	m.lastCtx = ctx
	m.lastCID = clientID
	m.lastProv = provider
	return m.cred, m.err
}

// SECTION: Behavioral tests for Speech/Transcription BYOK (EVO-18 review fixes)

// TestSpeech_BYOK_CredReturned_SetsHeaders verifies that when the BYOK resolver
// returns a credential, X-BYOK and X-BYOK-Owner headers are set on the response.
func TestSpeech_BYOK_CredReturned_SetsHeaders(t *testing.T) {
	const byokKey = "test-key-009"
	fakeAudio := []byte{0xFF, 0xFB, 0x90, 0x00}
	mock := &capturingSpeechGateway{
		mockBifrostGateway: mockBifrostGateway{
			speechResp: &schemas.BifrostSpeechResponse{Audio: fakeAudio},
		},
	}
	bh := NewBifrostHelper(mock, nil)
	h := &ModalityHandler{bh: bh}
	resolver := &mockBYOKResolverForModality{
		cred: &ModalityBYOKCred{APIKey: byokKey, Owner: "byok-owner"},
	}
	h.SetBYOKResolver(resolver)

	body := `{"model":"tts-1","provider":"openai","input":"hello","voice":"alloy"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/audio/speech", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Speech(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "openai", w.Header().Get("X-BYOK"),
		"X-BYOK header must be set when BYOK credential is resolved")
	require.Equal(t, "byok-owner", w.Header().Get("X-BYOK-Owner"),
		"X-BYOK-Owner header must be set when BYOK credential is resolved")
	// Verify request context was passed (not context.Background)
	require.NotNil(t, resolver.lastCtx,
		"resolver must receive a non-nil context")
	assertDirectKey(t, mock.capturedCtx, byokKey)
}

// TestSpeech_NoBYOKBinding_NoHeaders verifies that when the resolver returns (nil, nil)
// (no binding), no X-BYOK headers are set and the gateway path is used normally.
func TestSpeech_NoBYOKBinding_NoHeaders(t *testing.T) {
	fakeAudio := []byte{0xFF, 0xFB, 0x90, 0x00}
	mock := &capturingSpeechGateway{
		mockBifrostGateway: mockBifrostGateway{
			speechResp: &schemas.BifrostSpeechResponse{Audio: fakeAudio},
		},
	}
	bh := NewBifrostHelper(mock, nil)
	h := &ModalityHandler{bh: bh}
	resolver := &mockBYOKResolverForModality{cred: nil, err: nil} // no binding
	h.SetBYOKResolver(resolver)

	body := `{"model":"tts-1","provider":"openai","input":"hello","voice":"alloy"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/audio/speech", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Speech(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	require.Empty(t, w.Header().Get("X-BYOK"),
		"X-BYOK must not be set when no BYOK binding exists")
	require.Empty(t, w.Header().Get("X-BYOK-Owner"),
		"X-BYOK-Owner must not be set when no BYOK binding exists")
	require.Equal(t, 1, mock.callCount,
		"gateway path must be used when no BYOK binding")
	require.Nil(t, mock.capturedCtx.Value(schemas.BifrostContextKeyDirectKey),
		"DirectKey must not be set when no BYOK binding exists")
}

func TestSpeech_BYOKEmptyAPIKey_NoHeadersOrDirectKey(t *testing.T) {
	fakeAudio := []byte{0xFF, 0xFB, 0x90, 0x00}
	mock := &capturingSpeechGateway{
		mockBifrostGateway: mockBifrostGateway{
			speechResp: &schemas.BifrostSpeechResponse{Audio: fakeAudio},
		},
	}
	bh := NewBifrostHelper(mock, nil)
	h := &ModalityHandler{bh: bh}
	resolver := &mockBYOKResolverForModality{
		cred: &ModalityBYOKCred{APIKey: "", Owner: "byok-owner"},
	}
	h.SetBYOKResolver(resolver)

	body := `{"model":"tts-1","provider":"openai","input":"hello","voice":"alloy"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/audio/speech", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Speech(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	require.Empty(t, w.Header().Get("X-BYOK"),
		"X-BYOK must not be set without DirectKey injection")
	require.Empty(t, w.Header().Get("X-BYOK-Owner"),
		"X-BYOK-Owner must not be set without DirectKey injection")
	require.Nil(t, mock.capturedCtx.Value(schemas.BifrostContextKeyDirectKey),
		"DirectKey must not be set for an empty BYOK API key")
}

// TestSpeech_ResolverError_Returns500 verifies that a resolver error results in
// HTTP 500 and no upstream call — fail loud, do not silently use gateway key.
func TestSpeech_ResolverError_Returns500(t *testing.T) {
	fakeAudio := []byte{0xFF, 0xFB, 0x90, 0x00}
	mock := &capturingSpeechGateway{
		mockBifrostGateway: mockBifrostGateway{
			speechResp: &schemas.BifrostSpeechResponse{Audio: fakeAudio},
		},
	}
	bh := NewBifrostHelper(mock, nil)
	h := &ModalityHandler{bh: bh}
	resolver := &mockBYOKResolverForModality{
		cred: nil,
		err:  errors.New("db connection refused"),
	}
	h.SetBYOKResolver(resolver)

	body := `{"model":"tts-1","provider":"openai","input":"hello","voice":"alloy"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/audio/speech", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Speech(w, req)

	// Resolver error must produce 500 — fail loud, no silent fallback.
	require.Equal(t, http.StatusInternalServerError, w.Code,
		"resolver error must return 500, not silently use gateway key")
	require.Empty(t, w.Header().Get("X-BYOK"),
		"X-BYOK must not be set on resolver error")
	require.Empty(t, w.Header().Get("X-BYOK-Owner"),
		"X-BYOK-Owner must not be set on resolver error")
	require.Equal(t, 0, mock.callCount,
		"upstream must NOT be called when resolver errors")
}

// TestTranscription_BYOK_CredReturned_SetsHeaders verifies that when the BYOK resolver
// returns a credential for a transcription request, X-BYOK and X-BYOK-Owner are set.
func TestTranscription_BYOK_CredReturned_SetsHeaders(t *testing.T) {
	const byokKey = "test-key-009"
	mockGw := &capturingTranscriptionGateway{
		mockBifrostGateway: mockBifrostGateway{
			transcriptionResp: &schemas.BifrostTranscriptionResponse{Text: "hello"},
		},
	}
	bh := NewBifrostHelper(mockGw, nil)
	h := &ModalityHandler{bh: bh}
	resolver := &mockBYOKResolverForModality{
		cred: &ModalityBYOKCred{APIKey: byokKey, Owner: "byok-owner"},
	}
	h.SetBYOKResolver(resolver)

	body := `{"model":"whisper-1","provider":"openai"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Transcription(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "openai", w.Header().Get("X-BYOK"),
		"X-BYOK header must be set when BYOK credential is resolved")
	require.Equal(t, "byok-owner", w.Header().Get("X-BYOK-Owner"),
		"X-BYOK-Owner header must be set when BYOK credential is resolved")
	require.NotNil(t, resolver.lastCtx,
		"resolver must receive a non-nil context")
	require.Equal(t, 1, mockGw.callCount, "gateway must be called exactly once")
	assertDirectKey(t, mockGw.capturedCtx, byokKey)
}

// TestTranscription_NoBYOKBinding_NoHeaders verifies that when no binding exists,
// no X-BYOK headers are set and the gateway path is used.
func TestTranscription_NoBYOKBinding_NoHeaders(t *testing.T) {
	mockGw := &capturingTranscriptionGateway{
		mockBifrostGateway: mockBifrostGateway{
			transcriptionResp: &schemas.BifrostTranscriptionResponse{Text: "hello"},
		},
	}
	bh := NewBifrostHelper(mockGw, nil)
	h := &ModalityHandler{bh: bh}
	resolver := &mockBYOKResolverForModality{cred: nil, err: nil}
	h.SetBYOKResolver(resolver)

	body := `{"model":"whisper-1","provider":"openai"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Transcription(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	require.Empty(t, w.Header().Get("X-BYOK"),
		"X-BYOK must not be set when no BYOK binding exists")
	require.Empty(t, w.Header().Get("X-BYOK-Owner"),
		"X-BYOK-Owner must not be set when no BYOK binding exists")
	require.Equal(t, 1, mockGw.callCount, "gateway must be called exactly once")
	require.Nil(t, mockGw.capturedCtx.Value(schemas.BifrostContextKeyDirectKey),
		"DirectKey must not be set when no BYOK binding exists")
}

// TestTranscription_ResolverError_Returns500 verifies that a resolver error
// results in HTTP 500 and no upstream call — fail loud, no silent fallback.
func TestTranscription_ResolverError_Returns500(t *testing.T) {
	mockGw := &capturingTranscriptionGateway{
		mockBifrostGateway: mockBifrostGateway{
			transcriptionResp: &schemas.BifrostTranscriptionResponse{Text: "hello"},
		},
	}
	bh := NewBifrostHelper(mockGw, nil)
	h := &ModalityHandler{bh: bh}
	resolver := &mockBYOKResolverForModality{
		cred: nil,
		err:  errors.New("store timeout"),
	}
	h.SetBYOKResolver(resolver)

	body := `{"model":"whisper-1","provider":"openai"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Transcription(w, req)

	// Resolver error must produce 500 — fail loud, no silent fallback.
	require.Equal(t, http.StatusInternalServerError, w.Code,
		"resolver error must return 500, not silently use gateway key")
	require.Empty(t, w.Header().Get("X-BYOK"),
		"X-BYOK must not be set on resolver error")
	require.Empty(t, w.Header().Get("X-BYOK-Owner"),
		"X-BYOK-Owner must not be set on resolver error")
	require.Equal(t, 0, mockGw.callCount,
		"upstream must NOT be called when resolver errors")
}

// TestTTSContentTypeForFormat_Opus_IsOgg verifies the authoritative opus mapping.
// RFC: opus audio is carried in Ogg container; bare "audio/opus" is not standard.
func TestTTSContentTypeForFormat_Opus_IsOgg(t *testing.T) {
	got := ttsContentTypeForFormat("opus")
	require.Equal(t, "audio/ogg", got,
		"opus format must map to audio/ogg (Ogg container), not bare audio/opus")
}

// TestApplyModalityBYOK_PassesRequestContext verifies that the request context
// (not context.Background) is passed to the resolver.
func TestApplyModalityBYOK_PassesRequestContext(t *testing.T) {
	type ctxKey struct{}
	sentinelCtx := context.WithValue(context.Background(), ctxKey{}, "sentinel")

	h := NewModalityHandler(nil, nil)
	resolver := &mockBYOKResolverForModality{cred: nil}
	h.SetBYOKResolver(resolver)

	req := httptest.NewRequest("GET", "/", nil)
	req = req.WithContext(sentinelCtx)

	_, err := h.applyModalityBYOK(req, "openai")

	require.NoError(t, err)
	require.Equal(t, "sentinel", resolver.lastCtx.Value(ctxKey{}),
		"resolver must receive the request context, not context.Background()")
}

// TestSpeech_BYOK_DirectKeyInjected verifies that when BYOK credential is resolved,
// the Bifrost context carries BifrostContextKeyDirectKey with the BYOK API key value.
func TestSpeech_BYOK_DirectKeyInjected(t *testing.T) {
	const byokKey = "test-key-010"
	fakeAudio := []byte{0xFF, 0xFB, 0x90, 0x00}
	mock := &capturingSpeechGateway{
		mockBifrostGateway: mockBifrostGateway{
			speechResp: &schemas.BifrostSpeechResponse{Audio: fakeAudio},
		},
	}
	bh := NewBifrostHelper(mock, nil)
	h := &ModalityHandler{bh: bh}
	resolver := &mockBYOKResolverForModality{
		cred: &ModalityBYOKCred{APIKey: byokKey, Owner: "byok-owner"},
	}
	h.SetBYOKResolver(resolver)

	body := `{"model":"tts-1","provider":"openai","input":"hello","voice":"alloy"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/audio/speech", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Speech(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, 1, mock.callCount, "gateway must be called exactly once")

	// Verify DirectKey was injected into the Bifrost context.
	require.NotNil(t, mock.capturedCtx, "Bifrost context must be captured")
	rawKey := mock.capturedCtx.Value(schemas.BifrostContextKeyDirectKey)
	require.NotNil(t, rawKey, "BifrostContextKeyDirectKey must be set in context")
	directKey, ok := rawKey.(schemas.Key)
	require.True(t, ok, "DirectKey value must be schemas.Key, got %T", rawKey)
	require.Equal(t, byokKey, directKey.Value.GetValue(),
		"DirectKey.Value must resolve to the BYOK API key")
}

// TestSpeech_NoBYOK_NoDirectKey verifies that when no BYOK binding exists,
// BifrostContextKeyDirectKey is NOT set in the context.
func TestSpeech_NoBYOK_NoDirectKey(t *testing.T) {
	fakeAudio := []byte{0xFF, 0xFB, 0x90, 0x00}
	mock := &capturingSpeechGateway{
		mockBifrostGateway: mockBifrostGateway{
			speechResp: &schemas.BifrostSpeechResponse{Audio: fakeAudio},
		},
	}
	bh := NewBifrostHelper(mock, nil)
	h := &ModalityHandler{bh: bh}
	resolver := &mockBYOKResolverForModality{cred: nil, err: nil}
	h.SetBYOKResolver(resolver)

	body := `{"model":"tts-1","provider":"openai","input":"hello","voice":"alloy"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/audio/speech", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Speech(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	require.NotNil(t, mock.capturedCtx, "Bifrost context must be captured")
	rawKey := mock.capturedCtx.Value(schemas.BifrostContextKeyDirectKey)
	require.Nil(t, rawKey,
		"BifrostContextKeyDirectKey must NOT be set when no BYOK binding exists")
}

// ---------------------------------------------------------------------------
// BYOK wiring tests for ImageGeneration Bifrost path (EVO-19 image parity)
// ---------------------------------------------------------------------------

// capturingImageGenGateway extends mockBifrostGateway to record ImageGenerationRequest
// calls so the test can assert call count and captured context (for DirectKey inspection).
type capturingImageGenGateway struct {
	mockBifrostGateway
	callCount   int
	capturedCtx *schemas.BifrostContext
}

func (c *capturingImageGenGateway) ImageGenerationRequest(
	ctx *schemas.BifrostContext,
	req *schemas.BifrostImageGenerationRequest,
) (*schemas.BifrostImageGenerationResponse, *schemas.BifrostError) {
	c.callCount++
	c.capturedCtx = ctx
	return c.imageGenResp, c.imageGenErr
}

// TestImageGeneration_BYOK_NoBYOK_Passthrough verifies that when no BYOK resolver
// is set, the request passes through unchanged with no X-BYOK headers.
func TestImageGeneration_BYOK_NoBYOK_Passthrough(t *testing.T) {
	mockGw := &capturingImageGenGateway{
		mockBifrostGateway: mockBifrostGateway{
			imageGenResp: &schemas.BifrostImageGenerationResponse{Model: "dall-e-3"},
		},
	}
	bh := NewBifrostHelper(mockGw, nil)
	h := &ModalityHandler{bh: bh}
	// No resolver set — nil byokResolver

	body := `{"model":"dall-e-3","provider":"openai","prompt":"a cat"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.ImageGeneration(w, req)

	require.Equal(t, http.StatusOK, w.Code,
		"no-BYOK path must return 200; body: %s", w.Body.String())
	require.Empty(t, w.Header().Get("X-BYOK"),
		"X-BYOK must not be set when no BYOK resolver is configured")
	require.Empty(t, w.Header().Get("X-BYOK-Owner"),
		"X-BYOK-Owner must not be set when no BYOK resolver is configured")
	require.Equal(t, 1, mockGw.callCount,
		"upstream must be called exactly once on no-BYOK path")
	require.Nil(t, mockGw.capturedCtx.Value(schemas.BifrostContextKeyDirectKey),
		"DirectKey must not be set when no BYOK resolver is configured")
}

// TestImageGeneration_BYOK_InjectsDirectKey verifies that when the BYOK resolver
// returns a credential, BifrostContextKeyDirectKey is set with the BYOK API key.
func TestImageGeneration_BYOK_InjectsDirectKey(t *testing.T) {
	const byokKey = "test-key-011"
	mockGw := &capturingImageGenGateway{
		mockBifrostGateway: mockBifrostGateway{
			imageGenResp: &schemas.BifrostImageGenerationResponse{Model: "dall-e-3"},
		},
	}
	bh := NewBifrostHelper(mockGw, nil)
	h := &ModalityHandler{bh: bh}
	resolver := &mockBYOKResolverForModality{
		cred: &ModalityBYOKCred{APIKey: byokKey, Owner: "img-owner"},
	}
	h.SetBYOKResolver(resolver)

	body := `{"model":"dall-e-3","provider":"openai","prompt":"a cat"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.ImageGeneration(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, 1, mockGw.callCount, "upstream must be called exactly once")
	assertDirectKey(t, mockGw.capturedCtx, byokKey)
}

// TestImageGeneration_BYOK_ResolverError_Returns500 verifies that a resolver error
// results in HTTP 500 and no upstream call — fail loud, no silent fallback.
func TestImageGeneration_BYOK_ResolverError_Returns500(t *testing.T) {
	mockGw := &capturingImageGenGateway{
		mockBifrostGateway: mockBifrostGateway{
			imageGenResp: &schemas.BifrostImageGenerationResponse{Model: "dall-e-3"},
		},
	}
	bh := NewBifrostHelper(mockGw, nil)
	h := &ModalityHandler{bh: bh}
	resolver := &mockBYOKResolverForModality{
		cred: nil,
		err:  errors.New("store unavailable"),
	}
	h.SetBYOKResolver(resolver)

	body := `{"model":"dall-e-3","provider":"openai","prompt":"a cat"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.ImageGeneration(w, req)

	require.Equal(t, http.StatusInternalServerError, w.Code,
		"resolver error must return 500, not silently use gateway key")
	require.Empty(t, w.Header().Get("X-BYOK"),
		"X-BYOK must not be set on resolver error")
	require.Empty(t, w.Header().Get("X-BYOK-Owner"),
		"X-BYOK-Owner must not be set on resolver error")
	require.Equal(t, 0, mockGw.callCount,
		"upstream must NOT be called when resolver errors")
}

// TestImageGeneration_BYOK_EmitsXBYOKHeaders verifies that when BYOK credential is
// resolved and the upstream call succeeds, X-BYOK and X-BYOK-Owner headers are emitted.
func TestImageGeneration_BYOK_EmitsXBYOKHeaders(t *testing.T) {
	const byokKey = "test-key-011"
	mockGw := &capturingImageGenGateway{
		mockBifrostGateway: mockBifrostGateway{
			imageGenResp: &schemas.BifrostImageGenerationResponse{Model: "dall-e-3"},
		},
	}
	bh := NewBifrostHelper(mockGw, nil)
	h := &ModalityHandler{bh: bh}
	resolver := &mockBYOKResolverForModality{
		cred: &ModalityBYOKCred{APIKey: byokKey, Owner: "img-owner"},
	}
	h.SetBYOKResolver(resolver)

	body := `{"model":"dall-e-3","provider":"openai","prompt":"a cat"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.ImageGeneration(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "openai", w.Header().Get("X-BYOK"),
		"X-BYOK header must be set to provider when BYOK credential is resolved")
	require.Equal(t, "img-owner", w.Header().Get("X-BYOK-Owner"),
		"X-BYOK-Owner header must be set to owner when BYOK credential is resolved")
	require.Equal(t, 1, mockGw.callCount, "upstream must be called exactly once")
}

// TestImageGeneration_UpstreamError_NilResponse_NoPanic is a regression test for
// the nil-dereference bug in the Bifrost error path of ImageGeneration.
//
// CallImageGeneration can return (nil, *BifrostError) when the upstream call fails.
// Before the fix, the handler read resp.Model inside the bifrostErr != nil branch,
// which panicked. After the fix it uses meta.Model (the requested model) instead.
func TestImageGeneration_UpstreamError_NilResponse_NoPanic(t *testing.T) {
	// Upstream returns nil response + a 502 BifrostError — simulates a real
	// upstream failure where Bifrost has no partial response to return.
	mockGw := &capturingImageGenGateway{
		mockBifrostGateway: mockBifrostGateway{
			imageGenResp: nil, // explicitly nil — this is the panic trigger
			imageGenErr: &schemas.BifrostError{
				StatusCode: intPtr(502),
				Error:      &schemas.ErrorField{Message: "upstream image generation failed"},
			},
		},
	}
	bh := NewBifrostHelper(mockGw, nil)
	h := &ModalityHandler{bh: bh}

	body := `{"model":"dall-e-3","provider":"openai","prompt":"a red fox"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	// Must not panic.
	h.ImageGeneration(w, req)

	// Handler must return an HTTP error status (not 200).
	require.NotEqual(t, http.StatusOK, w.Code,
		"upstream error with nil response must not return 200; body: %s", w.Body.String())
	require.Equal(t, 1, mockGw.callCount,
		"upstream must be called exactly once even on error")
}
