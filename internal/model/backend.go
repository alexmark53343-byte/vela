package model

import "context"

// Backend is anything that can answer a prompt. The rest of Vela talks to this
// and never learns which one it got.
type Backend interface {
	Complete(ctx context.Context, messages []Message, opts Options) (string, error)
}

// Compile-time proof that both backends really are interchangeable.
var (
	_ Backend = (*Client)(nil)
	_ Backend = (*Anthropic)(nil)
)
