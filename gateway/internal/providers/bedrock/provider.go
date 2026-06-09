package bedrock

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"strings"
	"time"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	awsbedrock "github.com/aws/aws-sdk-go-v2/service/bedrock"
	bedrocktypes "github.com/aws/aws-sdk-go-v2/service/bedrock/types"
	bedrockruntime "github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	brtypes "github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
	"github.com/google/uuid"
	"github.com/stables-dev/stables/gateway/internal/providers"
	"path/filepath"
)

const (
	defaultRegion       = "us-east-1"
	defaultProfile      = "opencode-bedrock"
	defaultProviderName = "bedrock"

	// Throttle retry policy.
	throttleMaxAttempts = 3
	throttleBaseDelay   = 500 * time.Millisecond
	throttleMaxDelay    = 8 * time.Second
)

var aliasToModelID = map[string]string{
	// Anthropic Claude via Bedrock.
	// These models require cross-region inference profiles (on-demand throughput
	// is not supported for bare model IDs). The us.* profile IDs are used directly;
	// the resolveInferenceProfileID fallback is retained as a safety net.
	"claude-opus-4.7":   "us.anthropic.claude-opus-4-7",
	"claude-sonnet-4.6": "us.anthropic.claude-sonnet-4-6",
	"claude-haiku-4.5":  "us.anthropic.claude-haiku-4-5-20251001-v1:0",

	// Amazon Nova — cheap practical models.
	// NOTE: tool-call support is PARTIAL via Bedrock Converse API.
	// Nova Micro and Nova Lite do NOT support tool calls (Converse API rejects them).
	// Nova Pro supports tool calls but this slice explicitly rejects them at the
	// parseChatRequest layer to keep behavior uniform and safe. Track in provider hardening notes.
	"nova-micro": "amazon.nova-micro-v1:0",
	"nova-lite":  "amazon.nova-lite-v1:0",
	"nova-pro":   "amazon.nova-pro-v1:0",

	// Nova 2 Lite — next-gen Nova, cheap ($0.10/$0.40 per M tokens), validated OK in us-east-1.
	// Uses cross-region inference profile. Tool-call support: same partial
	// restriction as Nova v1 (rejected at parseChatRequest layer).
	"nova-2-lite": "us.amazon.nova-2-lite-v1:0",
	// DeepSeek R1 and Llama 3.3 70B removed: no pricing in project contracts,
	// and both are already covered (deepseek via OpenRouter, llama3.3 via openrouter free tier).
}

type converseAPI interface {
	Converse(ctx context.Context, params *bedrockruntime.ConverseInput, optFns ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseOutput, error)
	ConverseStream(ctx context.Context, params *bedrockruntime.ConverseStreamInput, optFns ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseStreamOutput, error)
}

type foundationModelsAPI interface {
	ListFoundationModels(ctx context.Context, params *awsbedrock.ListFoundationModelsInput, optFns ...func(*awsbedrock.Options)) (*awsbedrock.ListFoundationModelsOutput, error)
	ListInferenceProfiles(ctx context.Context, params *awsbedrock.ListInferenceProfilesInput, optFns ...func(*awsbedrock.Options)) (*awsbedrock.ListInferenceProfilesOutput, error)
}

type Config struct {
	Name    string
	Profile string
	Region  string
	Timeout time.Duration
}

type Provider struct {
	cfg    Config
	client converseAPI
	models foundationModelsAPI
}

type chatRequest struct {
	Model       string          `json:"model"`
	Messages    []chatMessage   `json:"messages"`
	Temperature *float64        `json:"temperature,omitempty"`
	MaxTokens   int             `json:"max_tokens,omitempty"`
	Stream      bool            `json:"stream,omitempty"`
	Tools       json.RawMessage `json:"tools,omitempty"`
	ToolChoice  interface{}     `json:"tool_choice,omitempty"`
	TopP        *float64        `json:"top_p,omitempty"`
	Stop        interface{}     `json:"stop,omitempty"`
}

type chatMessage struct {
	Role       string      `json:"role"`
	Content    interface{} `json:"content"`
	ToolCallID string      `json:"tool_call_id,omitempty"`
}

func New(cfg Config) *Provider {
	if cfg.Name == "" {
		cfg.Name = defaultProviderName
	}
	if cfg.Profile == "" {
		cfg.Profile = defaultSharedProfile()
	}
	if cfg.Region == "" {
		cfg.Region = defaultAWSRegion()
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 60 * time.Second
	}
	return &Provider{cfg: cfg}
}

func (p *Provider) Name() string { return p.cfg.Name }

func (p *Provider) IsPaid() bool { return true }

func IsConfigured() bool {
	if os.Getenv("BEDROCK_AWS_PROFILE") != "" || os.Getenv("AWS_PROFILE") != "" {
		return true
	}
	if os.Getenv("AWS_ACCESS_KEY_ID") != "" && os.Getenv("AWS_SECRET_ACCESS_KEY") != "" {
		return true
	}
	return sharedProfileExists(defaultProfile)
}

func (p *Provider) Health(ctx context.Context) providers.HealthStatus {
	if !IsConfigured() {
		return providers.HealthStatus{
			Status:      "unconfigured",
			Reason:      "no AWS Bedrock profile or credentials configured",
			AuthState:   "unknown",
			LastChecked: time.Now(),
		}
	}

	if err := p.ensureClients(ctx); err != nil {
		return providers.HealthStatus{
			Status:         "error",
			Reason:         err.Error(),
			AuthState:      "unknown",
			TransportState: "error",
			LastChecked:    time.Now(),
		}
	}

	start := time.Now()
	out, err := p.models.ListFoundationModels(ctx, &awsbedrock.ListFoundationModelsInput{
		ByOutputModality: bedrocktypes.ModelModalityText,
	})
	if err != nil {
		return providers.HealthStatus{
			Status:         "error",
			Reason:         sanitizeAWSError(err),
			AuthState:      authStateFromError(err),
			TransportState: transportStateFromError(err),
			LastChecked:    time.Now(),
		}
	}

	available := make(map[string]bool, len(out.ModelSummaries))
	for _, summary := range out.ModelSummaries {
		if summary.ModelId != nil {
			available[*summary.ModelId] = true
		}
	}

	missing := missingAliases(available)
	status := providers.HealthStatus{
		Status:         "healthy",
		LatencyMs:      int(time.Since(start).Milliseconds()),
		AuthState:      "ok",
		QuotaState:     "unknown",
		TransportState: "ok",
		LastChecked:    time.Now(),
	}
	if len(missing) > 0 {
		status.Status = "degraded"
		status.Reason = "missing preferred models: " + strings.Join(missing, ", ")
	}
	return status
}

// isThrottlingError returns true when err is an AWS ThrottlingException.
func isThrottlingError(err error) bool {
	var te *brtypes.ThrottlingException
	return errors.As(err, &te)
}

// throttleDelay returns the backoff duration for attempt n (0-based) with ±25% jitter.
// Sequence: 500ms, 1s, 2s, 4s … capped at throttleMaxDelay.
func throttleDelay(n int) time.Duration {
	d := throttleBaseDelay * (1 << uint(n))
	if d > throttleMaxDelay {
		d = throttleMaxDelay
	}
	// ±25% jitter
	jitter := time.Duration(rand.Int63n(int64(d) / 2))
	if rand.Intn(2) == 0 {
		return d + jitter/2
	}
	return d - jitter/2
}

func (p *Provider) Execute(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
	modelID, input, err := p.buildConverseInput(body)
	if err != nil {
		return nil, err
	}
	if err := p.ensureClients(ctx); err != nil {
		return nil, err
	}

	out, err := p.converseWithRetry(ctx, input)
	if err != nil {
		profileID, resolveErr := p.resolveInferenceProfileID(ctx, modelID, err)
		if resolveErr != nil {
			return nil, fmt.Errorf("bedrock converse: %w", err)
		}
		input.ModelId = &profileID
		out, err = p.converseWithRetry(ctx, input)
		if err != nil {
			return nil, fmt.Errorf("bedrock converse: %w", err)
		}
		modelID = profileID
	}

	respBody, tokensIn, tokensOut, err := buildChatCompletionResponse(modelID, out)
	if err != nil {
		return nil, err
	}

	return &providers.ProxyResponse{
		StatusCode: http.StatusOK,
		Body:       respBody,
		Provider:   p.cfg.Name,
		Model:      modelID,
		Headers: http.Header{
			"X-Bedrock-Input-Tokens":  []string{fmt.Sprintf("%d", tokensIn)},
			"X-Bedrock-Output-Tokens": []string{fmt.Sprintf("%d", tokensOut)},
		},
	}, nil
}

func (p *Provider) ExecuteStream(ctx context.Context, body []byte) (*providers.ProxyStreamResponse, error) {
	modelID, input, err := p.buildConverseStreamInput(body)
	if err != nil {
		return nil, err
	}
	if err := p.ensureClients(ctx); err != nil {
		return nil, err
	}

	out, err := p.converseStreamWithRetry(ctx, input)
	if err != nil {
		profileID, resolveErr := p.resolveInferenceProfileID(ctx, modelID, err)
		if resolveErr != nil {
			return nil, fmt.Errorf("bedrock converse stream: %w", err)
		}
		input.ModelId = &profileID
		out, err = p.converseStreamWithRetry(ctx, input)
		if err != nil {
			return nil, fmt.Errorf("bedrock converse stream: %w", err)
		}
		modelID = profileID
	}

	reader, writer := io.Pipe()
	go p.writeStreamEvents(writer, modelID, out)

	return &providers.ProxyStreamResponse{
		StatusCode: http.StatusOK,
		Body:       reader,
		Provider:   p.cfg.Name,
	}, nil
}

// converseWithRetry calls Converse and retries on ThrottlingException with
// exponential backoff (up to throttleMaxAttempts total attempts).
func (p *Provider) converseWithRetry(ctx context.Context, input *bedrockruntime.ConverseInput) (*bedrockruntime.ConverseOutput, error) {
	var lastErr error
	for attempt := 0; attempt < throttleMaxAttempts; attempt++ {
		out, err := p.client.Converse(ctx, input)
		if err == nil {
			return out, nil
		}
		lastErr = err
		if !isThrottlingError(err) {
			return nil, err
		}
		delay := throttleDelay(attempt)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
	}
	return nil, lastErr
}

// converseStreamWithRetry calls ConverseStream and retries on ThrottlingException
// with exponential backoff (up to throttleMaxAttempts total attempts).
func (p *Provider) converseStreamWithRetry(ctx context.Context, input *bedrockruntime.ConverseStreamInput) (*bedrockruntime.ConverseStreamOutput, error) {
	var lastErr error
	for attempt := 0; attempt < throttleMaxAttempts; attempt++ {
		out, err := p.client.ConverseStream(ctx, input)
		if err == nil {
			return out, nil
		}
		lastErr = err
		if !isThrottlingError(err) {
			return nil, err
		}
		delay := throttleDelay(attempt)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
	}
	return nil, lastErr
}

func (p *Provider) ensureClients(ctx context.Context) error {
	if p.client != nil && p.models != nil {
		return nil
	}

	loadCtx, cancel := context.WithTimeout(ctx, p.cfg.Timeout)
	defer cancel()

	optFns := []func(*awsconfig.LoadOptions) error{}
	if p.cfg.Profile != "" {
		optFns = append(optFns, awsconfig.WithSharedConfigProfile(p.cfg.Profile))
	}
	if p.cfg.Region != "" {
		optFns = append(optFns, awsconfig.WithRegion(p.cfg.Region))
	}

	cfg, err := awsconfig.LoadDefaultConfig(loadCtx, optFns...)
	if err != nil {
		return fmt.Errorf("load aws config: %w", err)
	}
	p.client = bedrockruntime.NewFromConfig(cfg)
	p.models = awsbedrock.NewFromConfig(cfg)
	return nil
}

func (p *Provider) buildConverseInput(body []byte) (string, *bedrockruntime.ConverseInput, error) {
	req, err := parseChatRequest(body)
	if err != nil {
		return "", nil, err
	}
	modelID, err := resolveModelID(req.Model)
	if err != nil {
		return "", nil, err
	}
	messages, system, err := convertMessages(req.Messages)
	if err != nil {
		return "", nil, err
	}
	input := &bedrockruntime.ConverseInput{
		ModelId:         &modelID,
		Messages:        messages,
		System:          system,
		InferenceConfig: buildInferenceConfig(req),
	}
	if len(req.Tools) > 0 {
		toolCfg, err := translateToolConfig(req.Tools, req.ToolChoice)
		if err != nil {
			return "", nil, err
		}
		input.ToolConfig = toolCfg
	}
	return modelID, input, nil
}

func (p *Provider) buildConverseStreamInput(body []byte) (string, *bedrockruntime.ConverseStreamInput, error) {
	modelID, input, err := p.buildConverseInput(body)
	if err != nil {
		return "", nil, err
	}
	streamInput := &bedrockruntime.ConverseStreamInput{
		ModelId:         input.ModelId,
		Messages:        input.Messages,
		System:          input.System,
		InferenceConfig: input.InferenceConfig,
		ToolConfig:      input.ToolConfig,
	}
	return modelID, streamInput, nil
}

func parseChatRequest(body []byte) (*chatRequest, error) {
	var req chatRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, fmt.Errorf("parse bedrock request: %w", err)
	}
	if req.Model == "" {
		return nil, fmt.Errorf("bedrock request missing model")
	}
	if len(req.Messages) == 0 {
		return nil, fmt.Errorf("bedrock request missing messages")
	}
	// Nova Micro and Nova Lite do not support tool calls via Bedrock Converse API.
	// Nova Pro does support tool calls — it is not blocked here.
	// Reject explicitly so callers get a clear error rather than silent failure.
	if len(req.Tools) > 0 || req.ToolChoice != nil {
		modelAlias := strings.TrimPrefix(req.Model, defaultProviderName+"/")
		if modelID, ok := aliasToModelID[modelAlias]; ok && isNovaModelWithoutToolSupport(modelID) {
			return nil, fmt.Errorf("bedrock provider does not support tool calls for Nova models")
		}
	}
	return &req, nil
}

func resolveModelID(model string) (string, error) {
	trimmed := strings.TrimPrefix(model, defaultProviderName+"/")
	if modelID, ok := aliasToModelID[trimmed]; ok {
		return modelID, nil
	}
	if strings.Contains(trimmed, ".") {
		return trimmed, nil
	}
	return "", fmt.Errorf("unsupported Bedrock model %q", model)
}

func convertMessages(src []chatMessage) ([]brtypes.Message, []brtypes.SystemContentBlock, error) {
	var messages []brtypes.Message
	var system []brtypes.SystemContentBlock

	for _, msg := range src {
		switch msg.Role {
		case "system":
			text, err := messageText(msg.Content)
			if err != nil {
				return nil, nil, err
			}
			text = strings.TrimSpace(text)
			if text == "" {
				continue
			}
			system = append(system, &brtypes.SystemContentBlockMemberText{Value: text})

		case "user":
			blocks, err := buildUserContentBlocks(msg.Content)
			if err != nil {
				return nil, nil, err
			}
			if len(blocks) == 0 {
				continue
			}
			messages = append(messages, brtypes.Message{
				Role:    brtypes.ConversationRoleUser,
				Content: blocks,
			})

		case "assistant":
			// Assistant content may be a plain string or an array containing
			// text and/or tool_use blocks.
			items, isArray := msg.Content.([]interface{})
			if isArray {
				blocks, err := buildAssistantToolUseContent(items)
				if err != nil {
					return nil, nil, err
				}
				if len(blocks) > 0 {
					messages = append(messages, brtypes.Message{
						Role:    brtypes.ConversationRoleAssistant,
						Content: blocks,
					})
				}
			} else {
				text, err := messageText(msg.Content)
				if err != nil {
					return nil, nil, err
				}
				text = strings.TrimSpace(text)
				if text == "" {
					continue
				}
				messages = append(messages, brtypes.Message{
					Role:    brtypes.ConversationRoleAssistant,
					Content: []brtypes.ContentBlock{&brtypes.ContentBlockMemberText{Value: text}},
				})
			}

		case "tool":
			// OpenAI "tool" role → Bedrock user message with ToolResultBlock.
			toolCallID := msg.ToolCallID
			block, err := buildToolResultBlock(msg.Content, toolCallID)
			if err != nil {
				return nil, nil, err
			}
			messages = append(messages, brtypes.Message{
				Role:    brtypes.ConversationRoleUser,
				Content: []brtypes.ContentBlock{block},
			})

		default:
			return nil, nil, fmt.Errorf("unsupported Bedrock message role %q", msg.Role)
		}
	}

	if len(messages) == 0 {
		return nil, nil, fmt.Errorf("bedrock request contains no routable messages")
	}
	return messages, system, nil
}

func messageText(content interface{}) (string, error) {
	switch v := content.(type) {
	case string:
		return v, nil
	case []interface{}:
		var parts []string
		for _, item := range v {
			block, ok := item.(map[string]interface{})
			if !ok {
				return "", fmt.Errorf("unsupported content block type")
			}
			typeName, _ := block["type"].(string)
			if typeName != "text" {
				return "", fmt.Errorf("bedrock provider only supports text content blocks in this slice")
			}
			text, _ := block["text"].(string)
			parts = append(parts, text)
		}
		return strings.Join(parts, "\n"), nil
	case nil:
		return "", nil
	default:
		return "", fmt.Errorf("unsupported content payload")
	}
}

// buildUserContentBlocks converts an OpenAI user message content payload to
// Bedrock ContentBlock slice. Handles:
//   - string → single text block
//   - []interface{} with text/image_url parts → mixed text + image blocks
func buildUserContentBlocks(content interface{}) ([]brtypes.ContentBlock, error) {
	switch v := content.(type) {
	case string:
		text := strings.TrimSpace(v)
		if text == "" {
			return nil, nil
		}
		return []brtypes.ContentBlock{&brtypes.ContentBlockMemberText{Value: text}}, nil
	case []interface{}:
		var blocks []brtypes.ContentBlock
		for _, item := range v {
			block, ok := item.(map[string]interface{})
			if !ok {
				return nil, fmt.Errorf("unsupported content block type")
			}
			typeName, _ := block["type"].(string)
			switch typeName {
			case "text":
				text, _ := block["text"].(string)
				text = strings.TrimSpace(text)
				if text != "" {
					blocks = append(blocks, &brtypes.ContentBlockMemberText{Value: text})
				}
			case "image_url":
				imgURL, _ := block["image_url"].(map[string]interface{})
				url, _ := imgURL["url"].(string)
				imgBlock, err := buildBedrockImageBlock(url)
				if err != nil {
					return nil, fmt.Errorf("image_url block: %w", err)
				}
				blocks = append(blocks, imgBlock)
			default:
				return nil, fmt.Errorf("bedrock: unsupported content block type %q", typeName)
			}
		}
		return blocks, nil
	case nil:
		return nil, nil
	default:
		return nil, fmt.Errorf("unsupported content payload")
	}
}

// buildBedrockImageBlock converts an OpenAI image URL string to a Bedrock
// ContentBlockMemberImage. Only base64 data URLs are supported (Bedrock
// Converse API requires raw bytes; URL-based images require fetching).
func buildBedrockImageBlock(url string) (*brtypes.ContentBlockMemberImage, error) {
	if !strings.HasPrefix(url, "data:") {
		return nil, fmt.Errorf("bedrock image: only data: URLs are supported (got %q)", url)
	}
	// data:<mediaType>;base64,<data>
	rest := strings.TrimPrefix(url, "data:")
	semi := strings.Index(rest, ";")
	if semi < 0 || !strings.HasPrefix(rest[semi+1:], "base64,") {
		return nil, fmt.Errorf("bedrock image: malformed data URL")
	}
	mediaType := rest[:semi]
	b64data := rest[semi+1+len("base64,"):]

	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(b64data, "="))
	if err != nil {
		return nil, fmt.Errorf("bedrock image: base64 decode: %w", err)
	}

	format, err := bedrockImageFormat(mediaType)
	if err != nil {
		return nil, err
	}

	return &brtypes.ContentBlockMemberImage{
		Value: brtypes.ImageBlock{
			Format: format,
			Source: &brtypes.ImageSourceMemberBytes{Value: raw},
		},
	}, nil
}

// bedrockImageFormat maps MIME type to Bedrock ImageFormat enum.
func bedrockImageFormat(mediaType string) (brtypes.ImageFormat, error) {
	switch mediaType {
	case "image/png":
		return brtypes.ImageFormatPng, nil
	case "image/jpeg", "image/jpg":
		return brtypes.ImageFormatJpeg, nil
	case "image/gif":
		return brtypes.ImageFormatGif, nil
	case "image/webp":
		return brtypes.ImageFormatWebp, nil
	default:
		return "", fmt.Errorf("bedrock image: unsupported media type %q", mediaType)
	}
}

func buildInferenceConfig(req *chatRequest) *brtypes.InferenceConfiguration {
	config := &brtypes.InferenceConfiguration{}
	if req.Temperature != nil {
		config.Temperature = float32Ptr(float32(*req.Temperature))
	}
	if req.TopP != nil {
		config.TopP = float32Ptr(float32(*req.TopP))
	}
	if req.MaxTokens > 0 {
		config.MaxTokens = int32Ptr(int32(req.MaxTokens))
	}
	switch stop := req.Stop.(type) {
	case string:
		if stop != "" {
			config.StopSequences = []string{stop}
		}
	case []interface{}:
		for _, item := range stop {
			if text, ok := item.(string); ok && text != "" {
				config.StopSequences = append(config.StopSequences, text)
			}
		}
	}
	if config.Temperature == nil && config.TopP == nil && config.MaxTokens == nil && len(config.StopSequences) == 0 {
		return nil
	}
	return config
}

func buildChatCompletionResponse(modelID string, out *bedrockruntime.ConverseOutput) ([]byte, int, int, error) {
	tokensIn, tokensOut := tokenUsage(out.Usage)

	message, hasMessage := out.Output.(*brtypes.ConverseOutputMemberMessage)
	var text string
	var toolCalls []map[string]interface{}

	if hasMessage {
		// Extract tool_use blocks first; fall back to text extraction.
		calls, err := extractToolCalls(message.Value.Content)
		if err != nil {
			return nil, 0, 0, err
		}
		if len(calls) > 0 {
			toolCalls = calls
		} else {
			text = extractOutputText(out.Output)
		}
	}

	finishReason := stopReasonToFinishReason(out.StopReason)

	msgPayload := map[string]interface{}{
		"role":    "assistant",
		"content": text,
	}
	if len(toolCalls) > 0 {
		msgPayload["tool_calls"] = toolCalls
		msgPayload["content"] = nil
	}

	resp := map[string]interface{}{
		"id":      "chatcmpl-bedrock-" + strings.ReplaceAll(uuid.NewString(), "-", ""),
		"object":  "chat.completion",
		"created": time.Now().Unix(),
		"model":   modelID,
		"choices": []map[string]interface{}{
			{
				"index":         0,
				"message":       msgPayload,
				"finish_reason": finishReason,
			},
		},
		"usage": map[string]int{
			"prompt_tokens":     tokensIn,
			"completion_tokens": tokensOut,
			"total_tokens":      tokensIn + tokensOut,
		},
	}
	body, err := json.Marshal(resp)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("marshal bedrock response: %w", err)
	}
	return body, tokensIn, tokensOut, nil
}

func extractOutputText(output brtypes.ConverseOutput) string {
	message, ok := output.(*brtypes.ConverseOutputMemberMessage)
	if !ok {
		return ""
	}
	var parts []string
	for _, block := range message.Value.Content {
		if textBlock, ok := block.(*brtypes.ContentBlockMemberText); ok {
			parts = append(parts, textBlock.Value)
		}
	}
	return strings.Join(parts, "")
}

func tokenUsage(usage *brtypes.TokenUsage) (int, int) {
	if usage == nil {
		return 0, 0
	}
	var in, out int
	if usage.InputTokens != nil {
		in = int(*usage.InputTokens)
	}
	if usage.OutputTokens != nil {
		out = int(*usage.OutputTokens)
	}
	return in, out
}

func (p *Provider) writeStreamEvents(writer *io.PipeWriter, modelID string, out *bedrockruntime.ConverseStreamOutput) {
	defer writer.Close()
	stream := out.GetStream()
	defer stream.Close()

	id := "chatcmpl-bedrock-" + strings.ReplaceAll(uuid.NewString(), "-", "")
	created := time.Now().Unix()
	finishReason := "stop"

	for event := range stream.Events() {
		switch v := event.(type) {
		case *brtypes.ConverseStreamOutputMemberContentBlockDelta:
			textDelta, ok := v.Value.Delta.(*brtypes.ContentBlockDeltaMemberText)
			if !ok || textDelta.Value == "" {
				continue
			}
			chunk := map[string]interface{}{
				"id":      id,
				"object":  "chat.completion.chunk",
				"created": created,
				"model":   modelID,
				"choices": []map[string]interface{}{{
					"index": 0,
					"delta": map[string]interface{}{"content": textDelta.Value},
				}},
			}
			if err := writeSSEChunk(writer, chunk); err != nil {
				writer.CloseWithError(err)
				return
			}
		case *brtypes.ConverseStreamOutputMemberMessageStop:
			finishReason = stopReasonToFinishReason(v.Value.StopReason)
		case *brtypes.ConverseStreamOutputMemberMetadata:
			_ = v
		}
	}

	if err := stream.Err(); err != nil {
		writer.CloseWithError(fmt.Errorf("bedrock stream: %w", err))
		return
	}

	finalChunk := map[string]interface{}{
		"id":      id,
		"object":  "chat.completion.chunk",
		"created": created,
		"model":   modelID,
		"choices": []map[string]interface{}{{
			"index":         0,
			"delta":         map[string]interface{}{},
			"finish_reason": finishReason,
		}},
	}
	if err := writeSSEChunk(writer, finalChunk); err != nil {
		writer.CloseWithError(err)
		return
	}
	_, _ = writer.Write([]byte("data: [DONE]\n\n"))
}

func writeSSEChunk(w io.Writer, payload map[string]interface{}) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, bytes.NewReader([]byte("data: ")))
	if err != nil {
		return err
	}
	if _, err := w.Write(body); err != nil {
		return err
	}
	_, err = io.Copy(w, bytes.NewReader([]byte("\n\n")))
	return err
}

func stopReasonToFinishReason(reason brtypes.StopReason) string {
	switch reason {
	case brtypes.StopReasonMaxTokens:
		return "length"
	case brtypes.StopReasonToolUse:
		return "tool_calls"
	default:
		return "stop"
	}
}

func sanitizeAWSError(err error) string {
	msg := err.Error()
	msg = strings.ReplaceAll(msg, "\n", " ")
	return strings.TrimSpace(msg)
}

func (p *Provider) resolveInferenceProfileID(ctx context.Context, modelID string, invokeErr error) (string, error) {
	if !requiresInferenceProfile(invokeErr) || p.models == nil {
		return "", invokeErr
	}
	out, err := p.models.ListInferenceProfiles(ctx, &awsbedrock.ListInferenceProfilesInput{})
	if err != nil {
		return "", err
	}
	for _, summary := range out.InferenceProfileSummaries {
		if summary.InferenceProfileId != nil && strings.Contains(*summary.InferenceProfileId, modelID) {
			return *summary.InferenceProfileId, nil
		}
		if summary.InferenceProfileArn != nil && strings.Contains(*summary.InferenceProfileArn, modelID) {
			return *summary.InferenceProfileArn, nil
		}
	}
	return "", invokeErr
}

func requiresInferenceProfile(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "inference profile") || strings.Contains(msg, "on-demand throughput isn't supported")
}

func authStateFromError(err error) string {
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "accessdenied") || strings.Contains(lower, "security token") || strings.Contains(lower, "expiredtoken") {
		return "expired"
	}
	return "unknown"
}

func transportStateFromError(err error) string {
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "timeout") || strings.Contains(lower, "connection") {
		return "error"
	}
	return "error"
}

func missingAliases(available map[string]bool) []string {
	var missing []string
	for alias, modelID := range aliasToModelID {
		if !available[modelID] {
			missing = append(missing, alias)
		}
	}
	return missing
}

func defaultSharedProfile() string {
	if profile := os.Getenv("BEDROCK_AWS_PROFILE"); profile != "" {
		return profile
	}
	if profile := os.Getenv("AWS_PROFILE"); profile != "" {
		return profile
	}
	if sharedProfileExists(defaultProfile) {
		return defaultProfile
	}
	return ""
}

func defaultAWSRegion() string {
	if region := os.Getenv("BEDROCK_AWS_REGION"); region != "" {
		return region
	}
	if region := os.Getenv("AWS_REGION"); region != "" {
		return region
	}
	if region := os.Getenv("AWS_DEFAULT_REGION"); region != "" {
		return region
	}
	return defaultRegion
}

func sharedProfileExists(profile string) bool {
	if profile == "" {
		return false
	}
	configFile := os.Getenv("AWS_CONFIG_FILE")
	if configFile == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		configFile = filepath.Join(home, ".aws", "config")
	}
	body, err := os.ReadFile(configFile)
	if err != nil {
		return false
	}
	needle := "[profile " + profile + "]"
	return strings.Contains(string(body), needle)
}

func int32Ptr(v int32) *int32 { return &v }

func float32Ptr(v float32) *float32 { return &v }
