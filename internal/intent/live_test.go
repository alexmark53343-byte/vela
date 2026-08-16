package intent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"
)

// TestLiveClassification checks the claims the README makes, against the real
// model rather than a fixture.
//
// A README that promises behaviour nobody re-ran is a press release. This is
// skipped unless VELA_LIVE points at a running llama-server, so the normal
// suite stays hermetic.
//
//	VELA_LIVE=http://127.0.0.1:PORT go test ./internal/intent -run Live -v
func TestLiveClassification(t *testing.T) {
	base := os.Getenv("VELA_LIVE")
	if base == "" {
		t.Skip("set VELA_LIVE to the llama-server address")
	}

	cases := []struct {
		request string
		want    Kind
	}{
		// English, as the README writes them.
		{"find my flight to Paris", SearchFiles},
		{"how much space is left", DiskUsage},
		{"what is the latest OBS version", WebLookup},
		{"create note.txt on the desktop", CreateFile},
		{"open spotify", LaunchApp},
		// Italian, as the user actually types them. This is the set that
		// matters: the panel speaks Italian, so the requests arrive in Italian.
		{"mi cerchi il mio volo a parigi?", SearchFiles},
		{"trova la config di minecraft", SearchFiles},
		{"quanto spazio mi resta", DiskUsage},
		{"cosa mi sta mangiando la ram", ListProcesses},
		{"che ore sono", GetTime},
		{"che versione di minecraft siamo arrivati", WebLookup},
		{"creami un file note.txt sul desktop", CreateFile},
		{"apri spotify", LaunchApp},
		{"crea una cartella progetti sul desktop", CreateFolder},
	}

	for _, c := range cases {
		t.Run(c.request, func(t *testing.T) {
			got, elapsed, err := classify(base, c.request)
			if err != nil {
				t.Fatalf("%v", err)
			}
			if got.Kind != c.want {
				t.Errorf("%q -> %s (want %s) in %s", c.request, got.Kind, c.want, elapsed)
				return
			}
			t.Logf("%-34s -> %-14s %s", c.request, got.Kind, elapsed.Round(time.Millisecond))
		})
	}
}

func classify(base, request string) (Intent, time.Duration, error) {
	body, _ := json.Marshal(map[string]any{
		"messages": []map[string]string{
			{"role": "system", "content": SystemPromptFor(os.Getenv("VELA_LANG"))},
			{"role": "user", "content": UserPrompt(request)},
		},
		"temperature":          0.1,
		"max_tokens":           300,
		"chat_template_kwargs": map[string]any{"enable_thinking": false},
		"response_format": map[string]any{
			"type": "json_schema",
			"json_schema": map[string]any{
				"name": "intent", "strict": true,
				"schema": json.RawMessage(Schema()),
			},
		},
	})

	started := time.Now()
	client := &http.Client{Timeout: 3 * time.Minute}
	resp, err := client.Post(base+"/v1/chat/completions",
		"application/json", bytes.NewReader(body))
	if err != nil {
		return Intent{}, 0, err
	}
	defer resp.Body.Close()

	var out struct {
		Choices []struct {
			Message struct{ Content string } `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return Intent{}, 0, err
	}
	if len(out.Choices) == 0 {
		return Intent{}, 0, fmt.Errorf("no answer")
	}
	in, err := Parse([]byte(out.Choices[0].Message.Content))
	return in, time.Since(started), err
}
