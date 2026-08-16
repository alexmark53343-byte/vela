package model

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alexm/vela/internal/hardware"
)

func newTestManager(t *testing.T) *Manager {
	t.Helper()
	root := t.TempDir()
	return NewManager(Paths{
		Models:  filepath.Join(root, "models"),
		Runtime: filepath.Join(root, "runtime"),
	}, Settings{KeepLoaded: true, GPUOffload: true}, nil)
}

func TestPlanNeverDownloadsAnything(t *testing.T) {
	m := newTestManager(t)
	status := m.Plan(capWith(hardware.TierBalanced, 12*gb, false), profileWith(500*gb, 0))

	// Choosing and installing are separate on purpose: installing is a
	// consequential action and needs the user to agree first.
	if status.Stage != StageNeedApproval {
		t.Fatalf("stage = %s, want %s", status.Stage, StageNeedApproval)
	}
	if status.Model == "" || status.SizeBytes == 0 {
		t.Error("the approval prompt has nothing to show the user")
	}
	if status.Source == "" {
		t.Error("the user must be told where the download comes from")
	}
	entries, _ := os.ReadDir(m.paths.Models)
	if len(entries) != 0 {
		t.Errorf("planning wrote %d files; it must write none", len(entries))
	}
}

func TestPlanReportsABlockedMachineWithoutOfferingADownload(t *testing.T) {
	m := newTestManager(t)
	cap := hardware.Capability{Tier: hardware.TierUnsupported,
		Blockers: []string{"this PC has 2.0 GB of memory"}}
	status := m.Plan(cap, profileWith(500*gb, 0))

	if status.Stage != StageBlocked {
		t.Fatalf("stage = %s, want %s", status.Stage, StageBlocked)
	}
	if status.Message == "" {
		t.Error("a blocked machine must be told why")
	}
	if status.SizeBytes != 0 {
		t.Error("a blocked machine was offered a download anyway")
	}
}

func TestInstallRefusesWithoutAPlan(t *testing.T) {
	m := newTestManager(t)
	err := m.Install(context.Background(), nil)
	if !errors.Is(err, ErrNotApproved) {
		t.Fatalf("err = %v, want ErrNotApproved", err)
	}
}

func TestLoadRefusesWithoutAPlan(t *testing.T) {
	m := newTestManager(t)
	if err := m.Load(context.Background(), hardware.Capability{}); !errors.Is(err, ErrNotApproved) {
		t.Fatalf("err = %v, want ErrNotApproved", err)
	}
}

func TestPlanSeesAnAlreadyInstalledModel(t *testing.T) {
	m := newTestManager(t)
	cap := capWith(hardware.TierBalanced, 12*gb, false)
	profile := profileWith(500*gb, 0)

	sel := Select(cap, profile)
	// Put both halves of the installation in place.
	if err := os.MkdirAll(m.paths.Models, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.ModelPath(sel.Model), []byte("weights"), 0o644); err != nil {
		t.Fatal(err)
	}
	rtDir := m.runtimeDir(sel.Runtime)
	if err := os.MkdirAll(rtDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rtDir, ServerExecutable), []byte("exe"), 0o755); err != nil {
		t.Fatal(err)
	}

	status := m.Plan(cap, profile)
	if status.Stage == StageNeedApproval {
		t.Fatal("an installed model was offered for download again")
	}
	if status.Stage != StageLoading {
		t.Fatalf("stage = %s, want %s", status.Stage, StageLoading)
	}
}

func TestStatusChangesAreObservable(t *testing.T) {
	m := newTestManager(t)
	var stages []Stage
	m.OnStatus(func(s Status) { stages = append(stages, s.Stage) })

	m.Plan(capWith(hardware.TierBalanced, 12*gb, false), profileWith(500*gb, 0))
	if len(stages) < 2 {
		t.Fatalf("observed %d status changes, want the selection then the verdict", len(stages))
	}
	if stages[0] != StageSelecting {
		t.Errorf("first stage = %s, want %s", stages[0], StageSelecting)
	}
}

func TestUnloadIsSafeWhenNothingIsLoaded(t *testing.T) {
	m := newTestManager(t)
	m.Unload("test") // must not panic
	if m.Status().Loaded {
		t.Error("status claims a model is loaded when none ever was")
	}
}

func TestDisablingKeepLoadedUnloadsImmediately(t *testing.T) {
	m := newTestManager(t)
	m.setStatus(func(s *Status) { s.Loaded = true })
	m.UpdateSettings(Settings{KeepLoaded: false})
	if m.Status().Loaded {
		t.Error("turning off keep-loaded did not give the memory back")
	}
}

func TestCancelIsSafeWithNoDownloadRunning(t *testing.T) {
	newTestManager(t).Cancel() // must not panic
}

func TestShutdownIsIdempotent(t *testing.T) {
	m := newTestManager(t)
	m.Shutdown()
	m.Shutdown()
}

// TestInstalledModelIsNotDescribedAsADownload is a regression test.
//
// With the weights already on disk the panel still showed the model's download
// size and its Hugging Face source while it was starting up, which reads as a
// second download beginning. Nothing was being fetched; the framing was simply
// wrong, and the user reasonably believed otherwise.
func TestInstalledModelIsNotDescribedAsADownload(t *testing.T) {
	m := newTestManager(t)
	cap := capWith(hardware.TierBalanced, 12*gb, false)
	profile := profileWith(500*gb, 0)

	sel := Select(cap, profile)
	if err := os.MkdirAll(m.paths.Models, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.ModelPath(sel.Model), []byte("weights"), 0o644); err != nil {
		t.Fatal(err)
	}
	rtDir := m.runtimeDir(sel.Runtime)
	if err := os.MkdirAll(rtDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rtDir, ServerExecutable), []byte("exe"), 0o755); err != nil {
		t.Fatal(err)
	}

	status := m.Plan(cap, profile)
	if !status.Installed {
		t.Fatal("the model is on disk but the status does not say so")
	}
	if status.SizeBytes != 0 {
		t.Errorf("size = %d; an installed model has nothing left to download", status.SizeBytes)
	}
	if status.Source != "" {
		t.Errorf("source = %q; showing where it would come from implies it is coming", status.Source)
	}
}

// stubBackend stands in for the cloud.
type stubBackend struct{}

func (stubBackend) Complete(context.Context, []Message, Options) (string, error) {
	return "{}", nil
}

// TestLoadDoesNothingOnCloud guards the resource promise from the other side:
// when the answers come from the network, asking Vela to load must not start an
// inference server and take the graphics card anyway.
func TestLoadDoesNothingOnCloud(t *testing.T) {
	m := NewManager(Paths{Models: t.TempDir(), Runtime: t.TempDir()}, Settings{}, nil)
	m.UseCloud(stubBackend{}, "stub")

	if err := m.Load(context.Background(), hardware.Capability{}); err != nil {
		t.Fatalf("Load with a cloud backend: %v", err)
	}
	if m.Status().Loaded {
		t.Fatal("cloud backend reported local weights as loaded")
	}
}

// TestLoadIsIdempotent checks the guard that stops the hotkey warm-up and the
// request behind it from starting two servers. Neither can succeed here (there
// is no runtime on disk), so the assertion is that concurrent callers are
// serialised and all come back rather than deadlocking or racing.
func TestLoadIsIdempotent(t *testing.T) {
	m := NewManager(Paths{Models: t.TempDir(), Runtime: t.TempDir()}, Settings{}, nil)

	done := make(chan error, 4)
	for i := 0; i < 4; i++ {
		go func() { done <- m.Load(context.Background(), hardware.Capability{}) }()
	}
	for i := 0; i < 4; i++ {
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			t.Fatal("concurrent Load calls did not all return")
		}
	}
	if m.Status().Loaded {
		t.Fatal("reported loaded with nothing installed")
	}
}
