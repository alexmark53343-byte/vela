package model

import (
	"testing"

	"github.com/alexm/vela/internal/hardware"
)

const gb = 1 << 30

func capWith(tier hardware.Tier, budget uint64, gpu bool) hardware.Capability {
	return hardware.Capability{Tier: tier, MemoryBudget: budget, GPUAcceleration: gpu}
}

func profileWith(freeDisk uint64, vram uint64) hardware.Profile {
	p := hardware.Profile{Storage: hardware.Storage{Free: freeDisk}}
	if vram > 0 {
		p.GPUs = []hardware.GPU{{Model: "Test GPU", VRAM: vram + gb, Discrete: true}}
	}
	return p
}

func TestCatalogueIsOrderedSmallestFirst(t *testing.T) {
	for i := 1; i < len(Catalogue); i++ {
		if Catalogue[i].Bytes <= Catalogue[i-1].Bytes {
			t.Fatalf("catalogue is not ascending: %s (%d) follows %s (%d)",
				Catalogue[i].ID, Catalogue[i].Bytes, Catalogue[i-1].ID, Catalogue[i-1].Bytes)
		}
	}
}

func TestEveryCatalogueEntryIsVerifiable(t *testing.T) {
	// A download that cannot be checked against a known digest is not a
	// verified download, and nothing may be installed without one.
	seen := map[string]bool{}
	for _, m := range Catalogue {
		if len(m.SHA256) != 64 {
			t.Errorf("%s has a %d-character hash; want a 64-character SHA-256", m.ID, len(m.SHA256))
		}
		if m.Bytes <= 0 {
			t.Errorf("%s has no pinned size", m.ID)
		}
		if m.Context <= 0 {
			t.Errorf("%s has no context window", m.ID)
		}
		if m.Name == "" || m.Repo == "" || m.File == "" {
			t.Errorf("%s is missing catalogue fields", m.ID)
		}
		if seen[m.ID] {
			t.Errorf("duplicate catalogue id %s", m.ID)
		}
		seen[m.ID] = true
	}
	for _, r := range Runtimes {
		if len(r.SHA256) != 64 {
			t.Errorf("runtime %s has no usable hash", r.ID)
		}
		if r.Bytes <= 0 {
			t.Errorf("runtime %s has no pinned size", r.ID)
		}
	}
}

func TestSelectPicksTheLargestModelThatFits(t *testing.T) {
	cap := capWith(hardware.TierHigh, 40*gb, false)
	sel := Select(cap, profileWith(500*gb, 0))
	if sel.Blocked != "" {
		t.Fatalf("unexpected block: %s", sel.Blocked)
	}
	if sel.Model.ID != "qwen3-32b-q4km" {
		t.Fatalf("chose %s, want the 32B model", sel.Model.ID)
	}
	if sel.Downgraded {
		t.Error("a machine that fits its tier should not be marked downgraded")
	}
}

func TestTierIsACeilingNotAPromise(t *testing.T) {
	// Classified Advanced, but only 3 GB can actually be spared right now.
	cap := capWith(hardware.TierAdvanced, 3*gb, false)
	sel := Select(cap, profileWith(500*gb, 0))

	if sel.Blocked != "" {
		t.Fatalf("unexpected block: %s", sel.Blocked)
	}
	if sel.Model.MemoryNeed() > cap.MemoryBudget {
		t.Fatalf("%s needs %d bytes but the budget is %d",
			sel.Model.ID, sel.Model.MemoryNeed(), cap.MemoryBudget)
	}
	if !sel.Downgraded {
		t.Error("choosing below the tier should be reported as a downgrade")
	}
	if len(sel.Reasons) == 0 {
		t.Error("a downgrade must come with an explanation")
	}
}

func TestSelectNeverExceedsTheTier(t *testing.T) {
	// Plenty of memory, but the machine was classified lightweight.
	cap := capWith(hardware.TierLightweight, 64*gb, false)
	sel := Select(cap, profileWith(500*gb, 0))
	if sel.Model.Tier != hardware.TierLightweight {
		t.Fatalf("chose a %s model for a lightweight machine", sel.Model.Tier)
	}
}

func TestSelectRefusesWhenDiskIsTooSmall(t *testing.T) {
	cap := capWith(hardware.TierHigh, 40*gb, false)
	sel := Select(cap, profileWith(1*gb, 0))
	if sel.Blocked == "" {
		t.Fatal("a 1 GB disk should block the download, not start it")
	}
	if sel.Model.ID != "" {
		t.Error("a blocked selection must not name a model to download")
	}
}

func TestSelectRefusesAnUnsupportedMachine(t *testing.T) {
	cap := hardware.Capability{Tier: hardware.TierUnsupported,
		Blockers: []string{"this PC has 2.0 GB of memory"}}
	sel := Select(cap, profileWith(500*gb, 0))
	if sel.Blocked == "" {
		t.Fatal("an unsupported machine must be blocked")
	}
	if sel.Blocked != "this PC has 2.0 GB of memory" {
		t.Errorf("the blocker should be passed through verbatim, got %q", sel.Blocked)
	}
}

func TestVideoMemoryRaisesTheCeilingWhenOffloading(t *testing.T) {
	// 5 GB of system budget but 13 GB of usable VRAM: the weights live on the
	// card, so the RAM figure must not be the binding constraint.
	cap := capWith(hardware.TierAdvanced, 5*gb, true)
	sel := Select(cap, profileWith(500*gb, 13*gb))

	if sel.Model.ID != "qwen3-14b-q4km" {
		t.Fatalf("chose %s; with 13 GB of VRAM the 14B model should fit", sel.Model.ID)
	}
	if !sel.Runtime.GPU {
		t.Error("a GPU-accelerated selection should use the GPU runtime build")
	}
}

func TestRuntimeVariantFollowsAcceleration(t *testing.T) {
	if r := RuntimeFor(capWith(hardware.TierBalanced, 8*gb, false)); r.GPU {
		t.Error("a machine without GPU acceleration got the GPU build")
	}
	if r := RuntimeFor(capWith(hardware.TierBalanced, 8*gb, true)); !r.GPU {
		t.Error("a GPU-accelerated machine got the CPU-only build")
	}
}

func TestFallbackWalksDownTheCatalogue(t *testing.T) {
	current, _ := ByID("qwen3-14b-q4km")
	next, ok := Fallback(current)
	if !ok || next.ID != "qwen3-8b-q4km" {
		t.Fatalf("fallback from 14B gave %s (ok=%v), want the 8B model", next.ID, ok)
	}
}

func TestFallbackStopsAtTheSmallestModel(t *testing.T) {
	if _, ok := Fallback(Smallest()); ok {
		t.Error("there is nothing smaller than the smallest model to fall back to")
	}
}

func TestFallbackFromAnUnknownModelLandsSomewhereSafe(t *testing.T) {
	next, ok := Fallback(Model{ID: "something-else"})
	if !ok || next.ID != Smallest().ID {
		t.Fatalf("fallback from an unknown model gave %s (ok=%v)", next.ID, ok)
	}
}

func TestMemoryNeedExceedsTheFileSize(t *testing.T) {
	// Budgeting for the weights alone ignores the KV cache, which is what
	// actually pushes a marginal machine into swap.
	for _, m := range Catalogue {
		if m.MemoryNeed() <= uint64(m.Bytes) {
			t.Errorf("%s claims to need %d bytes for a %d byte file",
				m.ID, m.MemoryNeed(), m.Bytes)
		}
	}
}

func TestURLPointsAtThePinnedFile(t *testing.T) {
	m, _ := ByID("qwen3-8b-q4km")
	want := "https://huggingface.co/Qwen/Qwen3-8B-GGUF/resolve/main/Qwen3-8B-Q4_K_M.gguf?download=true"
	if got := m.URL(); got != want {
		t.Errorf("URL = %q, want %q", got, want)
	}
}

// TestGPULayersNeverPromisesMoreThanFits is a regression test.
//
// The manager originally passed --n-gpu-layers -1 ("all of them") whenever the
// machine had a usable card. On an 8 GB RTX 3050 with an 8.4 GB model that is a
// confident plan that cannot succeed — precisely the plausible-but-wrong plan
// the specification asks to be caught before it runs.
func TestGPULayersNeverPromisesMoreThanFits(t *testing.T) {
	big, _ := ByID("qwen3-14b-q4km") // 8.4 GB, 40 layers
	const rtx3050Usable = 7 * gb

	layers := big.GPULayers(rtx3050Usable)
	if layers <= 0 {
		t.Fatal("a 7 GB card should still hold some of the model")
	}
	if layers >= big.Layers {
		t.Fatalf("claimed %d of %d layers fit in 7 GB; the model is %.1f GB",
			layers, big.Layers, float64(big.Bytes)/gb)
	}
	if big.FullyOffloaded(rtx3050Usable) {
		t.Error("a model larger than the card was reported as fully offloaded")
	}
}

func TestGPULayersOffloadsEverythingWhenItFits(t *testing.T) {
	small, _ := ByID("qwen3-4b-q4km") // 2.3 GB
	if got := small.GPULayers(16 * gb); got != small.Layers {
		t.Fatalf("with 16 GB of VRAM only %d of %d layers were offloaded", got, small.Layers)
	}
	if !small.FullyOffloaded(16 * gb) {
		t.Error("a model that fits was not reported as fully offloaded")
	}
}

func TestGPULayersIsZeroWithoutUsableVRAM(t *testing.T) {
	m, _ := ByID("qwen3-8b-q4km")
	if got := m.GPULayers(0); got != 0 {
		t.Errorf("GPULayers(0) = %d, want 0", got)
	}
	// A card too small even for the KV cache must not be handed layers.
	if got := m.GPULayers(1 << 20); got != 0 {
		t.Errorf("GPULayers(1 MB) = %d, want 0", got)
	}
}

func TestEveryCatalogueEntryDeclaresItsLayers(t *testing.T) {
	for _, m := range Catalogue {
		if m.Layers <= 0 {
			t.Errorf("%s has no layer count, so GPU offload cannot be sized", m.ID)
		}
	}
}
