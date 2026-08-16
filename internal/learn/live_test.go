package learn_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alexm/vela/internal/intent"
	"github.com/alexm/vela/internal/learn"
)

// TestLearningActuallyHelps measures whether remembering past requests improves
// classification, against the real model rather than a fixture.
//
// The claim "Vela learns" is easy to write and easy to fake: a store can fill
// with entries, tests can prove the entries survive a reload, and the assistant
// can still be exactly as wrong as it was on day one. So this runs the same
// hard requests twice — once with an empty memory, once with a memory of
// *different* phrasings of the same intents — and reports both numbers.
//
// The seeded examples deliberately never repeat a benchmark request. Feeding
// the model the answer and then congratulating it for reciting it would measure
// nothing at all.
//
//	VELA_LIVE=http://127.0.0.1:PORT go test ./internal/learn -run Live -v
func TestLearningActuallyHelps(t *testing.T) {
	base := os.Getenv("VELA_LIVE")
	if base == "" {
		t.Skip("set VELA_LIVE to the llama-server address")
	}
	lang := os.Getenv("VELA_LANG")
	if lang == "" {
		lang = "Italiano"
	}

	// The benchmark: how this user actually writes. Clipped, unpunctuated,
	// occasionally misspelt, often elliptical.
	bench := []struct {
		request string
		want    intent.Kind
	}{
		{"apri curse", intent.LaunchApp},
		{"chiudi curse", intent.CloseApp},
		{"buttalo giu curse", intent.CloseApp},
		{"partimi spotify", intent.LaunchApp},
		{"quanto mi resta", intent.DiskUsage},
		{"spazio disco", intent.DiskUsage},
		{"cosa mi mangia la ram", intent.ListProcesses},
		{"chi sta consumando", intent.ListProcesses},
		{"dammi l'ora", intent.GetTime},
		{"che giorno e oggi", intent.GetTime},
		{"trovami il curriculum", intent.SearchFiles},
		{"dove ho messo le foto del mare", intent.SearchFiles},
		{"il pdf della bolletta", intent.SearchFiles},
		{"fammi una cartella lavoro sul desktop", intent.CreateFolder},
		{"creami un txt sulla scrivania", intent.CreateFile},
		{"ultima versione di obs", intent.WebLookup},
		{"quanto costa la benzina oggi", intent.WebLookup},
		{"apri la cartella dei download", intent.OpenFolder},
	}

	// What a month of ordinary use would have left behind. Same intents,
	// different words.
	seed := []struct{ request, kind string }{
		{"apri discord", "LAUNCH_APP"},
		{"avvia steam", "LAUNCH_APP"},
		{"chiudi chrome", "CLOSE_APP"},
		{"termina steam", "CLOSE_APP"},
		{"quanto spazio libero ho", "GET_DISK_USAGE"},
		{"quanta memoria sta usando", "LIST_PROCESSES"},
		{"che ore sono adesso", "GET_TIME"},
		{"trova la fattura di marzo", "SEARCH_FILES"},
		{"cerca il documento della macchina", "SEARCH_FILES"},
		{"crea una cartella progetti", "CREATE_FOLDER"},
		{"crea un file appunti.txt", "CREATE_FILE"},
		{"ultima versione di firefox", "WEB_LOOKUP"},
		{"apri la cartella documenti", "OPEN_FOLDER"},
	}

	run := func(name string, store *learn.Store) int {
		correct := 0
		for _, c := range bench {
			block := ""
			if store != nil {
				block = store.Prompt(c.request)
			}
			got, elapsed, err := classify(base, lang, block, c.request)
			if err != nil {
				t.Fatalf("%s: %q: %v", name, c.request, err)
			}
			mark := "MISS"
			if got.Kind == c.want {
				mark = "ok  "
				correct++
			}
			t.Logf("%-8s %s %-34s -> %-14s want %-14s %s",
				name, mark, c.request, got.Kind, c.want,
				elapsed.Round(100*time.Millisecond))
		}
		return correct
	}

	empty := learn.Open(filepath.Join(t.TempDir(), "empty.json"), false)
	baseline := run("cold", empty)

	taught := learn.Open(filepath.Join(t.TempDir(), "taught.json"), false)
	for _, s := range seed {
		taught.LearnExample(s.request, s.kind)
	}
	learned := run("taught", taught)

	total := len(bench)
	t.Logf("")
	t.Logf("  with no memory:   %2d/%d  (%.0f%%)", baseline, total, 100*float64(baseline)/float64(total))
	t.Logf("  having been used: %2d/%d  (%.0f%%)", learned, total, 100*float64(learned)/float64(total))
	t.Logf("  difference:       %+d", learned-baseline)

	// The assertion is deliberately weak, because the honest claim is weak: a
	// memory of past phrasings must not make the assistant worse. Anything
	// stronger would be asserting a number that varies run to run on a
	// temperature-0.1 sample of eighteen requests.
	if learned < baseline {
		t.Errorf("learning made classification worse: %d correct with memory, %d without",
			learned, baseline)
	}
}

func classify(base, lang, learned, request string) (intent.Intent, time.Duration, error) {
	body, _ := json.Marshal(map[string]any{
		"messages": []map[string]string{
			{"role": "system", "content": intent.SystemPromptWith(lang, learned)},
			{"role": "user", "content": intent.UserPrompt(request)},
		},
		"temperature":          0.1,
		"max_tokens":           300,
		"chat_template_kwargs": map[string]any{"enable_thinking": false},
		"response_format": map[string]any{
			"type": "json_schema",
			"json_schema": map[string]any{
				"name": "intent", "strict": true,
				"schema": json.RawMessage(intent.Schema()),
			},
		},
	})

	started := time.Now()
	client := &http.Client{Timeout: 3 * time.Minute}
	resp, err := client.Post(base+"/v1/chat/completions",
		"application/json", bytes.NewReader(body))
	if err != nil {
		return intent.Intent{}, 0, err
	}
	defer resp.Body.Close()

	var out struct {
		Choices []struct {
			Message struct{ Content string } `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return intent.Intent{}, 0, err
	}
	if len(out.Choices) == 0 {
		return intent.Intent{}, 0, fmt.Errorf("no answer")
	}
	in, err := intent.Parse([]byte(out.Choices[0].Message.Content))
	return in, time.Since(started), err
}

// TestLearningHelpsWhereItShould is the harder half of the measurement.
//
// The first benchmark scored 18/18 with and without memory, which proves the
// memory is harmless and proves nothing else: there was no headroom. These
// requests are the ones a person types when they already know what they mean
// and the assistant does not — a bare application name, a pronoun, a habit.
// Nothing in the wording says what to do, so the only thing that can decide is
// what happened last time.
func TestLearningHelpsWhereItShould(t *testing.T) {
	base := os.Getenv("VELA_LIVE")
	if base == "" {
		t.Skip("set VELA_LIVE to the llama-server address")
	}
	lang := os.Getenv("VELA_LANG")
	if lang == "" {
		lang = "Italiano"
	}

	bench := []struct {
		request string
		want    intent.Kind
	}{
		{"curse", intent.LaunchApp},
		{"spotify", intent.LaunchApp},
		{"steam", intent.LaunchApp},
		{"il solito", intent.LaunchApp},
		{"ram", intent.ListProcesses},
		{"disco", intent.DiskUsage},
		{"ora", intent.GetTime},
		{"il curriculum", intent.SearchFiles},
		{"la bolletta", intent.SearchFiles},
		{"download", intent.OpenFolder},
	}

	// A history in which this person opens applications by name, checks the
	// machine with one word, and looks for documents by what they are.
	seed := []struct{ request, kind string }{
		{"discord", "LAUNCH_APP"},
		{"chrome", "LAUNCH_APP"},
		{"il solito discord", "LAUNCH_APP"},
		{"cpu", "LIST_PROCESSES"},
		{"memoria", "LIST_PROCESSES"},
		{"spazio", "GET_DISK_USAGE"},
		{"orario", "GET_TIME"},
		{"la fattura", "SEARCH_FILES"},
		{"il contratto", "SEARCH_FILES"},
		{"documenti", "OPEN_FOLDER"},
	}

	run := func(name string, store *learn.Store) int {
		correct := 0
		for _, c := range bench {
			block := ""
			if store != nil {
				block = store.Prompt(c.request)
			}
			got, _, err := classify(base, lang, block, c.request)
			if err != nil {
				t.Fatalf("%s: %q: %v", name, c.request, err)
			}
			mark := "MISS"
			if got.Kind == c.want {
				mark = "ok  "
				correct++
			}
			t.Logf("%-8s %s %-20s -> %-14s want %s", name, mark, c.request, got.Kind, c.want)
		}
		return correct
	}

	empty := learn.Open(filepath.Join(t.TempDir(), "empty.json"), false)
	baseline := run("cold", empty)

	taught := learn.Open(filepath.Join(t.TempDir(), "taught.json"), false)
	for _, s := range seed {
		taught.LearnExample(s.request, s.kind)
	}
	learned := run("taught", taught)

	total := len(bench)
	t.Logf("")
	t.Logf("  ambiguous, no memory:   %2d/%d  (%.0f%%)", baseline, total, 100*float64(baseline)/float64(total))
	t.Logf("  ambiguous, with memory: %2d/%d  (%.0f%%)", learned, total, 100*float64(learned)/float64(total))
	t.Logf("  difference:             %+d", learned-baseline)

	if learned < baseline {
		t.Errorf("memory made ambiguous requests worse: %d with, %d without", learned, baseline)
	}
}
