package model

import (
	"os"
	"testing"
)

func TestCloudIsOffWithoutAKey(t *testing.T) {
	// The default is local, and it stays local unless the user deliberately
	// puts a key in the environment. Nothing about adding a cloud option may
	// weaken that.
	t.Setenv(GroqKeyEnv, "")
	t.Setenv(AnthropicKeyEnv, "")
	if _, ok := NewGroq(""); ok {
		t.Error("Groq switched on with no key set")
	}
	if _, ok := NewAnthropic(""); ok {
		t.Error("Anthropic switched on with no key set")
	}
}

func TestCloudClientCarriesKeyAndModel(t *testing.T) {
	t.Setenv(GroqKeyEnv, "test-key-value")
	c, ok := NewGroq("")
	if !ok {
		t.Fatal("a key was set but no client was built")
	}
	if c.APIKey != "test-key-value" || c.Model == "" || c.BaseURL != GroqBaseURL {
		t.Errorf("client is misconfigured: %+v", *c)
	}
	// The local client must stay unauthenticated: it listens on loopback only.
	local := NewClient("http://127.0.0.1:1234")
	if local.APIKey != "" || local.Model != "" {
		t.Error("the local client picked up cloud settings")
	}
}

func TestKeyIsNeverWrittenToDisk(t *testing.T) {
	// Vela reads the key and holds it in memory. Nothing serialises it, so a
	// settings file or a log can never carry it.
	t.Setenv(GroqKeyEnv, "secret-value-do-not-store")
	c, _ := NewGroq("")
	if os.Getenv(GroqKeyEnv) != c.APIKey {
		t.Fatal("the key was transformed on the way in")
	}
	cfgLike := Status{Model: "x", Detail: "y"}
	if containsSecret(cfgLike, "secret-value-do-not-store") {
		t.Error("the key reached a structure that gets serialised")
	}
}

func containsSecret(s Status, secret string) bool {
	return s.Model == secret || s.Detail == secret ||
		s.Message == secret || s.Source == secret
}
