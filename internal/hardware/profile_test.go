package hardware

import "testing"

const gb = 1 << 30

func profileWith(totalRAM, availRAM uint64, cores int, gpus []GPU, freeDisk uint64) Profile {
	return Profile{
		CPU:     CPU{PhysCores: cores, LogCores: cores * 2, Model: "Test CPU"},
		Memory:  Memory{Total: totalRAM, Available: availRAM, Used: totalRAM - availRAM},
		GPUs:    gpus,
		Storage: Storage{Free: freeDisk, Total: freeDisk * 2},
	}
}

func TestTierFollowsAvailableMemoryNotTotal(t *testing.T) {
	// The machine has 32 GB but almost all of it is committed. Tiering off the
	// total would promise a model that cannot load.
	busy := profileWith(32*gb, 4*gb, 8, nil, 200*gb)
	if got := Classify(busy, false).Tier; got != TierLightweight {
		t.Fatalf("a 32 GB machine with 4 GB free classified as %s, want lightweight", got)
	}

	idle := profileWith(32*gb, 28*gb, 8, nil, 200*gb)
	if got := Classify(idle, false).Tier; got != TierAdvanced {
		t.Fatalf("a 32 GB machine with 28 GB free classified as %s, want advanced", got)
	}
}

// TestTierLadder walks the ladder the specification names: 8 GB lightweight,
// 16 GB balanced, 32 GB advanced, 64 GB and up high-performance.
func TestTierLadder(t *testing.T) {
	cases := []struct {
		name  string
		avail uint64
		want  Tier
	}{
		{"tiny", 3 * gb, TierUnsupported},
		{"8gb mostly free", 6 * gb, TierLightweight},
		{"16gb mostly free", 14 * gb, TierBalanced},
		{"32gb mostly free", 28 * gb, TierAdvanced},
		{"64gb mostly free", 56 * gb, TierHigh},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := profileWith(c.avail*2, c.avail, 8, nil, 200*gb)
			if got := Classify(p, false).Tier; got != c.want {
				t.Fatalf("got %s, want %s", got, c.want)
			}
		})
	}
}

func TestLowMemoryModeOverridesEverything(t *testing.T) {
	p := profileWith(64*gb, 56*gb, 16,
		[]GPU{{Model: "GeForce RTX 4090", VRAM: 24 * gb, Discrete: true}}, 500*gb)
	cap := Classify(p, true)
	if cap.Tier != TierLightweight {
		t.Fatalf("low-memory mode gave %s, want lightweight", cap.Tier)
	}
}

func TestIntegratedGraphicsAreNotCountedAsVRAM(t *testing.T) {
	// Integrated adapters carve their memory out of system RAM; counting it
	// would spend the same bytes twice.
	p := profileWith(16*gb, 12*gb, 8,
		[]GPU{{Model: "Intel(R) UHD Graphics 770", VRAM: 8 * gb, Discrete: false}}, 200*gb)
	if got := p.UsableVRAM(); got != 0 {
		t.Fatalf("UsableVRAM = %d for integrated graphics, want 0", got)
	}
	if Classify(p, false).GPUAcceleration {
		t.Fatal("GPU acceleration enabled on integrated graphics")
	}
}

func TestDiscreteVRAMLeavesCompositorHeadroom(t *testing.T) {
	p := profileWith(16*gb, 12*gb, 8,
		[]GPU{{Model: "GeForce RTX 4060", VRAM: 8 * gb, Discrete: true}}, 200*gb)
	want := uint64(7 * gb)
	if got := p.UsableVRAM(); got != want {
		t.Fatalf("UsableVRAM = %d, want %d (1 GB reserved for the desktop)", got, want)
	}
}

func TestSmallVRAMCardCannotBeUsedForOffload(t *testing.T) {
	p := profileWith(16*gb, 12*gb, 8,
		[]GPU{{Model: "GeForce GT 1030", VRAM: 1 * gb, Discrete: true}}, 200*gb)
	if got := p.UsableVRAM(); got != 0 {
		t.Fatalf("UsableVRAM = %d for a 1 GB card, want 0", got)
	}
}

func TestStrongGPULiftsAConstrainedMachine(t *testing.T) {
	base := profileWith(16*gb, 8*gb, 8, nil, 200*gb)
	if got := Classify(base, false).Tier; got != TierLightweight {
		t.Fatalf("baseline tier %s, want lightweight", got)
	}
	withGPU := profileWith(16*gb, 8*gb, 8,
		[]GPU{{Model: "GeForce RTX 4070", VRAM: 12 * gb, Discrete: true}}, 200*gb)
	cap := Classify(withGPU, false)
	if cap.Tier != TierBalanced {
		t.Fatalf("with a 12 GB card the tier is %s, want balanced", cap.Tier)
	}
	if !cap.GPUAcceleration {
		t.Fatal("GPU acceleration should be enabled with 11 GB usable VRAM")
	}
}

func TestBestGPUPrefersDiscreteOverLargerIntegrated(t *testing.T) {
	p := profileWith(16*gb, 12*gb, 8, []GPU{
		{Model: "Intel(R) UHD Graphics", VRAM: 16 * gb, Discrete: false},
		{Model: "GeForce RTX 4060", VRAM: 8 * gb, Discrete: true},
	}, 200*gb)
	g, ok := p.BestGPU()
	if !ok || g.Model != "GeForce RTX 4060" {
		t.Fatalf("BestGPU = %+v, want the discrete card", g)
	}
}

func TestLowDiskIsReportedAsABlocker(t *testing.T) {
	p := profileWith(16*gb, 12*gb, 8, nil, 2*gb)
	cap := Classify(p, false)
	if len(cap.Blockers) == 0 {
		t.Fatal("2 GB of free space should be reported as a blocker")
	}
}

func TestThreadsLeaveHeadroomForTheSystem(t *testing.T) {
	cases := []struct{ cores, want int }{{1, 1}, {2, 1}, {4, 3}, {8, 7}, {32, 8}}
	for _, c := range cases {
		p := profileWith(32*gb, 24*gb, c.cores, nil, 200*gb)
		if got := Classify(p, false).Threads; got != c.want {
			t.Errorf("%d cores gave %d threads, want %d", c.cores, got, c.want)
		}
	}
}

func TestUnreadableAvailableMemoryDegradesSafely(t *testing.T) {
	p := profileWith(16*gb, 0, 8, nil, 200*gb)
	cap := Classify(p, false)
	if cap.Tier == TierUnsupported {
		t.Fatal("unknown available memory should assume half of total, not give up")
	}
	if len(cap.Reasons) == 0 {
		t.Fatal("the assumption should be recorded in the reasons")
	}
}

func TestMemoryBudgetNeverSpendsEveryFreeByte(t *testing.T) {
	p := profileWith(16*gb, 15*gb, 8, nil, 200*gb)
	cap := Classify(p, false)
	if cap.MemoryBudget >= p.Memory.Available {
		t.Fatalf("budget %d must leave room below available %d", cap.MemoryBudget, p.Memory.Available)
	}
}

func TestTierLabelsAreUserFacing(t *testing.T) {
	want := map[Tier]string{
		TierLightweight: "Lightweight AI",
		TierBalanced:    "Balanced AI",
		TierAdvanced:    "Advanced AI",
		TierHigh:        "High-performance AI",
	}
	for tier, label := range want {
		if got := tier.Label(); got != label {
			t.Errorf("%s.Label() = %q, want %q", tier, got, label)
		}
	}
}

// TestBusyMachineIsNotDeclaredUnsupported is a regression test.
//
// On a real 32 GB desktop with Minecraft holding 20 GB, detection reported
// 1.7 GB available and the machine was classified "unsupported" — a verdict
// about what happened to be running, not about the PC. Windows reclaims cached
// pages on demand, so a snapshot must never condemn the hardware.
func TestBusyMachineIsNotDeclaredUnsupported(t *testing.T) {
	p := profileWith(32*gb, 1700*1024*1024, 6,
		[]GPU{{Model: "NVIDIA GeForce RTX 3050", VRAM: 8 * gb, Discrete: true}}, 400*gb)
	cap := Classify(p, false)

	if cap.Tier == TierUnsupported {
		t.Fatal("a 32 GB PC with a game running was declared unsupported")
	}
	if !cap.MemoryPressure {
		t.Error("the transient pressure should be flagged so the interface can explain it")
	}
	if !cap.GPUAcceleration {
		t.Error("a 8 GB discrete card should still enable GPU offload")
	}
	if len(cap.Reasons) == 0 {
		t.Error("the reclaim assumption should be recorded")
	}
}

func TestFreeingMemoryRaisesTheTier(t *testing.T) {
	gpu := []GPU{{Model: "NVIDIA GeForce RTX 3050", VRAM: 8 * gb, Discrete: true}}
	busy := Classify(profileWith(32*gb, 1700*1024*1024, 6, gpu, 400*gb), false)
	idle := Classify(profileWith(32*gb, 28*gb, 6, gpu, 400*gb), false)

	order := map[Tier]int{TierUnsupported: 0, TierLightweight: 1, TierBalanced: 2,
		TierAdvanced: 3, TierHigh: 4}
	if order[idle.Tier] <= order[busy.Tier] {
		t.Fatalf("freeing memory did not raise the tier: busy=%s idle=%s", busy.Tier, idle.Tier)
	}
	if idle.MemoryPressure {
		t.Error("an idle machine should not be flagged as under memory pressure")
	}
}

func TestGenuinelySmallMachineIsStillUnsupported(t *testing.T) {
	p := profileWith(2*gb, 1*gb, 2, nil, 100*gb)
	cap := Classify(p, false)
	if cap.Tier != TierUnsupported {
		t.Fatalf("a 2 GB PC classified as %s, want unsupported", cap.Tier)
	}
	if len(cap.Blockers) == 0 {
		t.Error("the reason it cannot run should be stated")
	}
}
