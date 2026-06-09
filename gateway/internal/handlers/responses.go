package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
)

// ResponsesHandler adapts OpenAI Responses API format to Chat Completions.
type ResponsesHandler struct {
	chatHandler http.HandlerFunc
}

// NewResponsesHandler creates a Responses API adapter.
func NewResponsesHandler(chatHandler http.HandlerFunc) *ResponsesHandler {
	return &ResponsesHandler{chatHandler: chatHandler}
}

// Handle processes POST /v1/responses requests.
func (h *ResponsesHandler) Handle(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{"failed to read body"})
		return
	}

	var reqBody responsesRequest
	if err := json.Unmarshal(body, &reqBody); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{"invalid JSON"})
		return
	}

	if reqBody.Stream {
		if err := validateResponsesStreamRequest(&reqBody); err != nil {
			writeUnsupportedStreamingError(w, err.Error())
			return
		}
		h.handleStream(w, r, &reqBody)
		return
	}

	chatBody := convertResponsesAPIToChat(&reqBody)
	chatJSON, err := json.Marshal(chatBody)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to marshal chat request"})
		return
	}

	// Delegate to ChatCompletion via recorder
	chatReq, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, "/v1/chat/completions", bytes.NewReader(chatJSON))
	chatReq.Header = r.Header.Clone()
	chatReq.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	h.chatHandler(rec, chatReq)

	if rec.Code != http.StatusOK {
		// Pass through error as-is
		for k, vs := range rec.Header() {
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(rec.Code)
		w.Write(rec.Body.Bytes())
		return
	}

	var chatResp chatCompletionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &chatResp); err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to parse chat response"})
		return
	}

	resp := convertChatToResponsesAPI(&chatResp, reqBody.Model)
	for k, vs := range rec.Header() {
		if k == "Content-Type" || k == "Content-Length" {
			continue
		}
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// --- Request types ---

type responsesRequest struct {
	Model           string               `json:"model"`
	Input           []responsesInputItem `json:"input"`
	Instructions    string               `json:"instructions,omitempty"`
	Stream          bool                 `json:"stream,omitempty"`
	Temperature     *float64             `json:"temperature,omitempty"`
	TopP            *float64             `json:"top_p,omitempty"`
	MaxOutputTokens *int                 `json:"max_output_tokens,omitempty"`
	Tools           []json.RawMessage    `json:"tools,omitempty"`
	ToolChoice      json.RawMessage      `json:"tool_choice,omitempty"`
	Reasoning       *responsesReasoning  `json:"reasoning,omitempty"`
	Seed            *int                 `json:"seed,omitempty"`
	Text            *responsesTextFormat `json:"text,omitempty"`
}

type responsesInputItem struct {
	Type      string          `json:"type"`
	Role      string          `json:"role,omitempty"`
	Content   json.RawMessage `json:"content,omitempty"`
	CallID    string          `json:"call_id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Arguments string          `json:"arguments,omitempty"`
	Output    string          `json:"output,omitempty"`
}

type responsesReasoning struct {
	Effort string `json:"effort,omitempty"`
}

type responsesTextFormat struct {
	Format json.RawMessage `json:"format,omitempty"`
}
