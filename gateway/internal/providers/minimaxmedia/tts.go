package minimaxmedia

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// Default voice/format choices chosen to match the OpenAI-TTS defaults so
// clients can drop in MiniMax without re-tuning their audio pipeline.
const (
	DefaultTTSModel    = "speech-2.8-hd"
	DefaultVoiceID     = "English_Insightful_Speaker"
	DefaultAudioFormat = "mp3"
	DefaultSampleRate  = 32000
)

// SynthesizeRequest is the normalised internal shape. The handler layer
// translates OpenAI /v1/audio/speech payloads into this; we translate it
// into MiniMax's native t2a_v2 body below.
type SynthesizeRequest struct {
	Model      string
	Text       string
	VoiceID    string
	Speed      float64 // 1.0 = default; MiniMax range 0.5..2.0
	Format     string  // mp3 | pcm | flac | wav
	SampleRate int
	Emotion    string // optional; "auto" by default
	Stream     bool
}

// SynthesizeResponse carries the decoded audio bytes plus MiniMax bookkeeping
// that the handler uses when writing the usage_logs row.
type SynthesizeResponse struct {
	Audio      []byte
	Format     string
	Model      string
	TraceID    string
	InputChars int
}

type ttsRequestBody struct {
	Model         string         `json:"model"`
	Text          string         `json:"text"`
	Stream        bool           `json:"stream"`
	VoiceSetting  map[string]any `json:"voice_setting,omitempty"`
	AudioSetting  map[string]any `json:"audio_setting,omitempty"`
	Emotion       string         `json:"emotion,omitempty"`
	LanguageBoost string         `json:"language_boost,omitempty"`
	OutputFormat  string         `json:"output_format,omitempty"`
	_             struct{}       `json:"-"`
}

type ttsResponseBody struct {
	Data struct {
		Audio  string `json:"audio"`  // hex-encoded binary
		Status int    `json:"status"` // MiniMax internal
	} `json:"data"`
	ExtraInfo struct {
		AudioFormat     string `json:"audio_format"`
		AudioSampleRate int    `json:"audio_sample_rate"`
		AudioLengthMs   int    `json:"audio_length"`
		CharCount       int    `json:"usage_characters"`
	} `json:"extra_info"`
	TraceID  string   `json:"trace_id"`
	BaseResp baseResp `json:"base_resp"`
}

// Synthesize calls t2a_v2 and decodes the hex-framed audio back to bytes.
// stream=true is intentionally unsupported here — the handler surface is
// one-shot JSON; a streaming path would need its own SSE plumbing.
func (c *Client) Synthesize(ctx context.Context, req SynthesizeRequest) (*SynthesizeResponse, error) {
	if req.Text == "" {
		return nil, fmt.Errorf("text required")
	}
	model := req.Model
	if model == "" {
		model = DefaultTTSModel
	}
	voice := req.VoiceID
	if voice == "" {
		voice = DefaultVoiceID
	}
	format := req.Format
	if format == "" {
		format = DefaultAudioFormat
	}
	sr := req.SampleRate
	if sr == 0 {
		sr = DefaultSampleRate
	}
	speed := req.Speed
	if speed == 0 {
		speed = 1.0
	}

	body := ttsRequestBody{
		Model:  model,
		Text:   req.Text,
		Stream: false,
		VoiceSetting: map[string]any{
			"voice_id": voice,
			"speed":    speed,
		},
		AudioSetting: map[string]any{
			"format":      format,
			"sample_rate": sr,
		},
		Emotion:      req.Emotion,
		OutputFormat: "hex",
	}

	raw, _, err := c.do(ctx, TTSPath, body)
	if err != nil {
		return nil, err
	}
	var parsed ttsResponseBody
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	if err := parsed.BaseResp.err(); err != nil {
		return nil, err
	}
	if parsed.Data.Audio == "" {
		return nil, fmt.Errorf("empty audio payload (trace_id=%s)", parsed.TraceID)
	}

	audio, err := hex.DecodeString(parsed.Data.Audio)
	if err != nil {
		return nil, fmt.Errorf("decode hex audio: %w", err)
	}
	outFormat := parsed.ExtraInfo.AudioFormat
	if outFormat == "" {
		outFormat = format
	}
	return &SynthesizeResponse{
		Audio:      audio,
		Format:     outFormat,
		Model:      model,
		TraceID:    parsed.TraceID,
		InputChars: parsed.ExtraInfo.CharCount,
	}, nil
}
