package model

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client talks to any OpenAI-compatible endpoint.
//
// That is llama-server locally, and it is also Groq, which speaks the same
// shape. One client for both is not a coincidence worth spending code on: the
// dialect is the same, so the only differences are an address, a key and a
// model name.
type Client struct {
	BaseURL string
	// APIKey is empty for the local runtime, which needs no authentication
	// because it only listens on loopback.
	APIKey string
	// Model names the remote model. The local runtime serves whatever it was
	// started with and ignores this.
	Model string
	HTTP  *http.Client
}

// NewClient returns a client for a running server.
func NewClient(baseURL string) *Client {
	return &Client{
		BaseURL: baseURL,
		// Generation on a CPU-bound machine is slow; the caller's context is
		// what actually bounds a request, so the transport limit is generous.
		HTTP: &http.Client{Timeout: 10 * time.Minute},
	}
}

// Message is one turn of the conversation sent to the model.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model    string    `json:"model,omitempty"`
	Messages []Message `json:"messages"`
	// ChatTemplateKwargs turns off Qwen3's reasoning pass. Measured on a 14B:
	// the same schema-constrained request took 46.2s and 337 tokens with it on,
	// 6.5s and 44 tokens with it off. For filling four fields, the reasoning is
	// pure latency.
	ChatTemplateKwargs map[string]any  `json:"chat_template_kwargs,omitempty"`
	Temperature        float64         `json:"temperature"`
	TopP               float64         `json:"top_p,omitempty"`
	MaxTokens          int             `json:"max_tokens,omitempty"`
	Stream             bool            `json:"stream"`
	ResponseFormat     *responseFormat `json:"response_format,omitempty"`
}

type responseFormat struct {
	Type       string      `json:"type"`
	JSONSchema *jsonSchema `json:"json_schema,omitempty"`
}

type jsonSchema struct {
	Name   string          `json:"name"`
	Strict bool            `json:"strict"`
	Schema json.RawMessage `json:"schema"`
}

type chatResponse struct {
	Choices []struct {
		Message      Message `json:"message"`
		FinishReason string  `json:"finish_reason"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Options tune a single generation.
type Options struct {
	Temperature float64
	MaxTokens   int
	// Schema constrains the reply to a JSON document matching it. The runtime
	// compiles the schema into a grammar, so a malformed reply becomes
	// impossible rather than merely unlikely — which is what lets the planner
	// trust what it parses.
	Schema json.RawMessage
	// SchemaName labels the schema for the runtime's own diagnostics.
	SchemaName string
}

// Complete asks the model for a reply and returns its raw text.
func (c *Client) Complete(ctx context.Context, messages []Message, opts Options) (string, error) {
	if opts.MaxTokens == 0 {
		opts.MaxTokens = 1024
	}
	body := chatRequest{
		Model:              c.Model,
		Messages:           messages,
		Temperature:        opts.Temperature,
		MaxTokens:          opts.MaxTokens,
		ChatTemplateKwargs: map[string]any{"enable_thinking": false},
	}
	if len(opts.Schema) > 0 {
		name := opts.SchemaName
		if name == "" {
			name = "response"
		}
		body.ResponseFormat = &responseFormat{
			Type:       "json_schema",
			JSONSchema: &jsonSchema{Name: name, Strict: true, Schema: opts.Schema},
		}
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(c.BaseURL, "/")+"/v1/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("the local AI did not respond: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", err
	}

	var out chatResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("the local AI returned something unreadable")
	}
	if out.Error != nil && out.Error.Message != "" {
		return "", fmt.Errorf("the local AI reported: %s", out.Error.Message)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("the local AI returned %s", resp.Status)
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("the local AI returned no answer")
	}
	return out.Choices[0].Message.Content, nil
}

// CompleteJSON asks for a schema-constrained reply and decodes it into dst.
//
// Even with a grammar in force the reply is treated as untrusted data: it is
// decoded into a known shape and nothing else. Whatever the model produced is
// an input to validation, never an instruction.
func (c *Client) CompleteJSON(ctx context.Context, messages []Message, opts Options, dst any) error {
	if len(opts.Schema) == 0 {
		return fmt.Errorf("CompleteJSON requires a schema")
	}
	text, err := c.Complete(ctx, messages, opts)
	if err != nil {
		return err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("the local AI returned an empty answer")
	}
	if err := json.Unmarshal([]byte(text), dst); err != nil {
		return fmt.Errorf("the local AI produced an answer Vela could not read: %w", err)
	}
	return nil
}

// Health reports whether the runtime is answering.
func (c *Client) Health(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		strings.TrimRight(c.BaseURL, "/")+"/health", nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("runtime health check returned %s", resp.Status)
	}
	return nil
}
