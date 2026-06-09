package minimaxmedia

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	DefaultImageModel       = "image-01"
	DefaultImageAspectRatio = "1:1"
)

// GenerateRequest is the normalised internal shape. The handler translates
// OpenAI /v1/images/generations into this.
type GenerateRequest struct {
	Model       string
	Prompt      string
	N           int    // 1..9; MiniMax caps at 9
	AspectRatio string // "1:1" | "16:9" | …
	// ResponseFormat is always base64 at the wire level — the handler returns
	// either b64_json or a proxied data URL depending on the client request.
}

// GenerateResponse collects the decoded images + bookkeeping.
type GenerateResponse struct {
	Images  [][]byte
	Model   string
	TraceID string
}

type imageRequestBody struct {
	Model          string `json:"model"`
	Prompt         string `json:"prompt"`
	N              int    `json:"n,omitempty"`
	AspectRatio    string `json:"aspect_ratio,omitempty"`
	ResponseFormat string `json:"response_format"`
}

type imageResponseBody struct {
	Data struct {
		ImageBase64 []string `json:"image_base64"`
	} `json:"data"`
	Model    string   `json:"model"`
	TraceID  string   `json:"id"`
	BaseResp baseResp `json:"base_resp"`
}

// Generate calls /v1/image_generation and decodes the base64 payloads to bytes.
func (c *Client) Generate(ctx context.Context, req GenerateRequest) (*GenerateResponse, error) {
	if req.Prompt == "" {
		return nil, fmt.Errorf("prompt required")
	}
	model := NormalizeImageModelID(req.Model)
	if model == "" {
		model = DefaultImageModel
	}
	aspect := req.AspectRatio
	if aspect == "" {
		aspect = DefaultImageAspectRatio
	}
	n := req.N
	if n <= 0 {
		n = 1
	}
	if n > 9 {
		n = 9
	}

	body := imageRequestBody{
		Model:          model,
		Prompt:         req.Prompt,
		N:              n,
		AspectRatio:    aspect,
		ResponseFormat: "base64",
	}

	raw, _, err := c.do(ctx, ImagePath, body)
	if err != nil {
		return nil, err
	}
	var parsed imageResponseBody
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	if err := parsed.BaseResp.err(); err != nil {
		return nil, err
	}
	if len(parsed.Data.ImageBase64) == 0 {
		return nil, fmt.Errorf("empty image payload (trace_id=%s)", parsed.TraceID)
	}

	images := make([][]byte, 0, len(parsed.Data.ImageBase64))
	for i, s := range parsed.Data.ImageBase64 {
		decoded, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			return nil, fmt.Errorf("decode image[%d]: %w", i, err)
		}
		images = append(images, decoded)
	}
	return &GenerateResponse{
		Images:  images,
		Model:   parsed.Model,
		TraceID: parsed.TraceID,
	}, nil
}

// NormalizeImageModelID converts accepted MiniMax image model aliases to the
// lowercase upstream IDs expected by MiniMax's native image_generation API.
func NormalizeImageModelID(model string) string {
	model = strings.TrimSpace(model)
	if strings.HasPrefix(strings.ToLower(model), "minimax/") {
		model = model[len("minimax/"):]
	}
	lower := strings.ToLower(model)
	switch lower {
	case DefaultImageModel, "image-01-live":
		return lower
	default:
		return model
	}
}
