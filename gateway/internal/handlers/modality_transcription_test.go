package handlers

import (
	"bytes"
	"mime/multipart"
	"strings"
	"testing"
)

func buildMultipart(t *testing.T, fields map[string]string, fileField, filename string, fileBody []byte) (body []byte, contentType string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatalf("write field %s: %v", k, err)
		}
	}
	if fileField != "" {
		w, err := mw.CreateFormFile(fileField, filename)
		if err != nil {
			t.Fatalf("create form file: %v", err)
		}
		if _, err := w.Write(fileBody); err != nil {
			t.Fatalf("write file: %v", err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	return buf.Bytes(), mw.FormDataContentType()
}

func TestParseTranscriptionMultipart_Basic(t *testing.T) {
	body, ct := buildMultipart(t,
		map[string]string{"model": "whisper-1", "response_format": "json"},
		"file", "probe.wav", []byte("RIFF....fakeaudiobytes"),
	)
	got, err := parseTranscriptionMultipart(body, ct)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got.Model != "whisper-1" {
		t.Errorf("model = %q, want whisper-1", got.Model)
	}
	if got.ResponseFormat != "json" {
		t.Errorf("response_format = %q, want json", got.ResponseFormat)
	}
	if got.Filename != "probe.wav" {
		t.Errorf("filename = %q, want probe.wav", got.Filename)
	}
	if string(got.File) != "RIFF....fakeaudiobytes" {
		t.Errorf("file bytes mismatch: %q", got.File)
	}
}

func TestParseTranscriptionMultipart_AllFields(t *testing.T) {
	body, ct := buildMultipart(t,
		map[string]string{
			"model":                     "gpt-4o-transcribe",
			"provider":                  "openai",
			"language":                  "en",
			"prompt":                    "podcast interview",
			"response_format":           "verbose_json",
			"temperature":               "0.35",
			"timestamp_granularities[]": "segment",
		},
		"file", "a.mp3", []byte("x"),
	)
	got, err := parseTranscriptionMultipart(body, ct)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got.Language != "en" || got.Prompt != "podcast interview" {
		t.Errorf("language/prompt wrong: %+v", got)
	}
	if got.Temperature == nil || *got.Temperature != 0.35 {
		t.Errorf("temperature = %v, want 0.35", got.Temperature)
	}
	if len(got.TimestampGranularities) != 1 || got.TimestampGranularities[0] != "segment" {
		t.Errorf("timestamp_granularities = %v", got.TimestampGranularities)
	}
	if got.Provider != "openai" {
		t.Errorf("provider = %q", got.Provider)
	}
}

func TestParseTranscriptionMultipart_MissingBoundary(t *testing.T) {
	if _, err := parseTranscriptionMultipart([]byte("whatever"), "multipart/form-data"); err == nil {
		t.Fatal("expected error for missing boundary")
	}
}

func TestParseTranscriptionMultipart_FileSizeCap(t *testing.T) {
	// Craft a part that overshoots the cap by 1 byte.
	huge := bytes.Repeat([]byte{0xAB}, maxTranscriptionFileBytes+1)
	body, ct := buildMultipart(t, map[string]string{"model": "whisper-1"}, "file", "big.bin", huge)
	_, err := parseTranscriptionMultipart(body, ct)
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("expected size-cap error, got %v", err)
	}
}

func TestIsMultipartContentType(t *testing.T) {
	cases := map[string]bool{
		"multipart/form-data; boundary=xyz":   true,
		"Multipart/Form-Data; boundary=xyz":   true,
		"  multipart/form-data; boundary=xyz": true,
		"application/json":                    false,
		"":                                    false,
		"multipart/mixed; boundary=xyz":       false,
	}
	for ct, want := range cases {
		if got := isMultipartContentType(ct); got != want {
			t.Errorf("isMultipartContentType(%q) = %v, want %v", ct, got, want)
		}
	}
}
