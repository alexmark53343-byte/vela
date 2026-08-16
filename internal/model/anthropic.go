package model

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// Anthropic is a cloud backend, used when the local runtime is switched off.
//
// This exists as a temporary alternative, not as the product: both
// specifications are explicit that Vela needs no account and no API key, and
// nothing here changes that default. It is off unless a key is present, and the
// panel says plainly when a request left the machine.
//
// The key is read from the environment and never written to disk by Vela. That
// is deliberate: a credential Vela stores is a credential Vela can leak.
type Anthropic struct {
	APIKey string
	Model  string
	HTTP   *http.Client
}

// AnthropicKeyEnv is where the key is read from.
const AnthropicKeyEnv = "ANTHROPIC_API_KEY"

// DefaultAnthropicModel is a fast model: the job here is filling in a small
// form, not writing essays.
const DefaultAnthropicModel = "claude-sonnet-5"

// NewAnthropic builds a cloud client, or reports that no key is available.
func NewAnthropic(model string) (*Anthropic, bool) {
	key := strings.TrimSpace(os.Getenv(AnthropicKeyEnv))
	if key == "" {
		return nil, false
	}
	if model == "" {
		model = DefaultAnthropicModel
	}
	return &Anthropic{
		APIKey: key,
		Model:  model,
		HTTP:   &http.Client{Timeout: 90 * time.Second},
	}, true
}

type anthropicRequest struct {
	Model       string          `json:"model"`
	MaxTokens   int             `json:"max_tokens"`
	System      string          `json:"system,omitempty"`
	Messages    []anthropicMsg  `json:"messages"`
	Tools       []anthropicTool `json:"tools,omitempty"`
	ToolChoice  map[string]any  `json:"tool_choice,omitempty"`
	Temperature float64         `json:"temperature,omitempty"`
}

type anthropicMsg struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type anthropicTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type anthropicResponse struct {
	Content []struct {
		Type  string          `json:"type"`
		Text  string          `json:"text"`
		Input json.RawMessage `json:"input"`
	} `json:"content"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Complete answers a request, matching the local client's signature so the rest
// of Vela cannot tell which backend it is talking to.
//
// When a schema is supplied it is sent as a single forced tool. That is the
// closest this API has to the grammar the local runtime compiles: the model
// must produce arguments matching the schema rather than being asked politely
// for JSON and trusted.
func (a *Anthropic) Complete(ctx context.Context, messages []Message, opts Options) (string, error) {
	if opts.MaxTokens == 0 {
		opts.MaxTokens = 1024
	}

	req := anthropicRequest{
		Model:       a.Model,
		MaxTokens:   opts.MaxTokens,
		Temperature: opts.Temperature,
	}
	for _, m := range messages {
		if m.Role == "system" {
			// Anthropic takes the system prompt as its own field rather than a
			// message.
			if req.System != "" {
				req.System += "\n\n"
			}
			req.System += m.Content
			continue
		}
		req.Messages = append(req.Messages, anthropicMsg{Role: m.Role, Content: m.Content})
	}
	if len(req.Messages) == 0 {
		return "", fmt.Errorf("nothing to send")
	}

	name := opts.SchemaName
	if name == "" {
		name = "respond"
	}
	if len(opts.Schema) > 0 {
		req.Tools = []anthropicTool{{
			Name:        name,
			Description: "Return the structured result.",
			InputSchema: opts.Schema,
		}}
		req.ToolChoice = map[string]any{"type": "tool", "name": name}
	}

	payload, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://api.anthropic.com/v1/messages", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("content-type", "application/json")
	httpReq.Header.Set("x-api-key", a.APIKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")

	resp, err := a.HTTP.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("the cloud AI could not be reached: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}

	var out anthropicResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("the cloud AI returned something unreadable")
	}
	if out.Error != nil && out.Error.Message != "" {
		// The key is never echoed back into an error the user might paste
		// somewhere.
		return "", fmt.Errorf("the cloud AI reported: %s", out.Error.Message)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("the cloud AI returned %s", resp.Status)
	}

	for _, block := range out.Content {
		// A forced tool call carries the structured answer in its input.
		if len(block.Input) > 0 {
			return string(block.Input), nil
		}
	}
	for _, block := range out.Content {
		if block.Text != "" {
			return block.Text, nil
		}
	}
	return "", fmt.Errorf("the cloud AI returned no answer")
}
