package handlers

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"strconv"
	"strings"

	"github.com/maximhq/bifrost/core/schemas"
)

// SECTION: OpenAI /v1/audio/transcriptions multipart parsing
//
// The OpenAI Whisper / gpt-4o-transcribe endpoint is always multipart/form-data:
// a `file` part plus form fields (model, language, prompt, response_format,
// temperature, timestamp_granularities[]). JSON is never valid on this path.
// The previous handler ran json.Unmarshal on the raw body and returned
// {"error":"invalid JSON"} on every real SDK request. Fixed by dispatching
// multipart bodies through parseTranscriptionMultipart here and building a
// structured BifrostTranscriptionRequest.

// transcriptionMultipart is the parsed form ready to feed the Bifrost request.
type transcriptionMultipart struct {
	Model                  string
	Provider               string
	File                   []byte
	Filename               string
	Language               string
	Prompt                 string
	ResponseFormat         string
	Temperature            *float64
	TimestampGranularities []string
}

// maxTranscriptionFileBytes mirrors OpenAI's 25 MB per-request cap. The
// body already rides through http.MaxBytesReader with maxRequestBodySize,
// so this only guards the `file` part specifically.
const maxTranscriptionFileBytes = 25 << 20

// parseTranscriptionMultipart splits an OpenAI-style multipart payload into
// the fields Bifrost needs. Returns a structured record or a user-facing
// error message (caller writes the 400).
func parseTranscriptionMultipart(body []byte, contentType string) (*transcriptionMultipart, error) {
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return nil, fmt.Errorf("invalid Content-Type: %w", err)
	}
	boundary, ok := params["boundary"]
	if !ok || boundary == "" {
		return nil, fmt.Errorf("multipart boundary missing in Content-Type")
	}

	reader := multipart.NewReader(bytes.NewReader(body), boundary)
	out := &transcriptionMultipart{}

	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read multipart: %w", err)
		}
		name := part.FormName()
		switch name {
		case "file":
			if err := parseFilePart(part, out); err != nil {
				return nil, err
			}
		case "model":
			out.Model = readPartString(part)
		case "provider":
			out.Provider = readPartString(part)
		case "language":
			out.Language = readPartString(part)
		case "prompt":
			out.Prompt = readPartString(part)
		case "response_format":
			out.ResponseFormat = readPartString(part)
		case "temperature":
			parseTemperaturePart(part, out)
		case "timestamp_granularities[]", "timestamp_granularities":
			out.TimestampGranularities = append(out.TimestampGranularities, readPartString(part))
		default:
			_ = part.Close()
		}
	}

	return out, nil
}

// readPartString drains a non-file part and returns the trimmed string.
func readPartString(part *multipart.Part) string {
	defer part.Close()
	b, _ := io.ReadAll(io.LimitReader(part, 64*1024))
	return strings.TrimSpace(string(b))
}

// parseFilePart reads the file part with size limit and populates out.File/out.Filename.
func parseFilePart(part *multipart.Part, out *transcriptionMultipart) error {
	data, rerr := io.ReadAll(io.LimitReader(part, maxTranscriptionFileBytes+1))
	_ = part.Close()
	if rerr != nil {
		return fmt.Errorf("read file part: %w", rerr)
	}
	if len(data) > maxTranscriptionFileBytes {
		return fmt.Errorf("file exceeds %d bytes", maxTranscriptionFileBytes)
	}
	out.File = data
	out.Filename = part.FileName()
	return nil
}

// parseTemperaturePart parses the temperature field from a multipart part.
func parseTemperaturePart(part *multipart.Part, out *transcriptionMultipart) {
	if raw := readPartString(part); raw != "" {
		if v, perr := strconv.ParseFloat(raw, 64); perr == nil {
			out.Temperature = &v
		}
	}
}

// bifrostTranscriptionFromMultipart converts the parsed form into the
// Bifrost schema so downstream provider code gets a native struct, not a
// raw multipart blob.
func bifrostTranscriptionFromMultipart(m *transcriptionMultipart, provider schemas.ModelProvider, effectiveModel string) *schemas.BifrostTranscriptionRequest {
	req := &schemas.BifrostTranscriptionRequest{
		Provider: provider,
		Model:    effectiveModel,
		Input: &schemas.TranscriptionInput{
			File:     m.File,
			Filename: m.Filename,
		},
	}

	applyTranscriptionParams(req, m)

	return req
}

// isMultipartContentType returns true when a Content-Type header marks a
// multipart/form-data body.
func isMultipartContentType(ct string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(ct)), "multipart/form-data")
}

// applyTranscriptionParams populates optional transcription parameters when at
// least one is set.
func applyTranscriptionParams(req *schemas.BifrostTranscriptionRequest, m *transcriptionMultipart) {
	if m.Language == "" && m.Prompt == "" && m.ResponseFormat == "" && m.Temperature == nil && len(m.TimestampGranularities) == 0 {
		return
	}
	params := &schemas.TranscriptionParameters{}
	if m.Language != "" {
		params.Language = &m.Language
	}
	if m.Prompt != "" {
		params.Prompt = &m.Prompt
	}
	if m.ResponseFormat != "" {
		params.ResponseFormat = &m.ResponseFormat
	}
	if m.Temperature != nil {
		params.Temperature = m.Temperature
	}
	if len(m.TimestampGranularities) > 0 {
		params.TimestampGranularities = append(params.TimestampGranularities, m.TimestampGranularities...)
	}
	req.Params = params
}
