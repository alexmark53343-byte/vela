package model

import (
	"net/http"
	"os"
	"strings"
	"time"
)

// Groq is a hosted backend with a free tier, reached through the same
// OpenAI-shaped client as the local runtime.
//
// It is here because this machine has one graphics card and sometimes another
// application needs it. Local stays the default; this is a switch, not a
// direction.
const (
	GroqKeyEnv       = "GROQ_API_KEY"
	GroqBaseURL      = "https://api.groq.com/openai/v1"
	DefaultGroqModel = "llama-3.3-70b-versatile"
)

// NewGroq builds a cloud client when a key is present in the environment.
//
// The key is read, never stored: a credential Vela writes down is a credential
// Vela can leak.
func NewGroq(model string) (*Client, bool) {
	key := strings.TrimSpace(os.Getenv(GroqKeyEnv))
	if key == "" {
		return nil, false
	}
	if model == "" {
		model = DefaultGroqModel
	}
	return &Client{
		BaseURL: GroqBaseURL,
		APIKey:  key,
		Model:   model,
		HTTP:    &http.Client{Timeout: 60 * time.Second},
	}, true
}
