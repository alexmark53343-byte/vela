// Package hardware builds the capability profile that drives model selection.
//
// The specification is emphatic that this must not be a RAM-only heuristic:
// the profile carries CPU width, real available memory, GPU and VRAM, and free
// storage, and the tiering function weighs all of them.
package hardware

import "fmt"

// Tier is the capability class a machine lands in. The user only ever sees the
// Label; the rest is for the model catalogue.
type Tier string

const (
	TierLightweight Tier = "lightweight"
	TierBalanced    Tier = "balanced"
	TierAdvanced    Tier = "advanced"
	TierHigh        Tier = "high_performance"
	// TierUnsupported means we could not find a configuration that fits.
	TierUnsupported Tier = "unsupported"
)

// Label is the phrasing shown to a non-technical user.
func (t Tier) Label() string {
	switch t {
	case TierLightweight:
		return "Lightweight AI"
	case TierBalanced:
		return "Balanced AI"
	case TierAdvanced:
		return "Advanced AI"
	case TierHigh:
		return "High-performance AI"
	default:
		return "Unsupported"
	}
}

// CPU describes the processor.
type CPU struct {
	Vendor       string  `json:"vendor"`
	Model        string  `json:"model"`
	Architecture string  `json:"architecture"`
	PhysCores    int     `json:"physical_cores"`
	LogCores     int     `json:"logical_cores"`
	MHz          float64 `json:"mhz"`
	// LoadPercent is the instantaneous total utilisation at detection time.
	LoadPercent float64 `json:"load_percent"`
	// FreeCapacity is the share of the CPU not currently in use, the number
	// that actually matters when deciding how many inference threads to spend.
	FreeCapacity float64 `json:"free_capacity"`
}

// Memory describes system RAM, in bytes.
type Memory struct {
	Total     uint64 `json:"total"`
	Available uint64 `json:"available"`
	Used      uint64 `json:"used"`
}

// GPU describes one display adapter.
type GPU struct {
	Vendor        string `json:"vendor"`
	Model         string `json:"model"`
	VRAM          uint64 `json:"vram"`
	DriverVersion string `json:"driver_version"`
	// Discrete is a best-effort classification; integrated adapters share
	// system RAM and must not be treated as free VRAM.
	Discrete bool `json:"discrete"`
}

// Storage describes the volume that will hold model weights.
type Storage struct {
	Path  string `json:"path"`
	Total uint64 `json:"total"`
	Free  uint64 `json:"free"`
}

// OS describes the host Windows install.
type OS struct {
	Name         string `json:"name"`
	Version      string `json:"version"`
	Build        string `json:"build"`
	Architecture string `json:"architecture"`
}

// Profile is the complete hardware picture.
type Profile struct {
	CPU     CPU     `json:"cpu"`
	Memory  Memory  `json:"memory"`
	GPUs    []GPU   `json:"gpus"`
	Storage Storage `json:"storage"`
	OS      OS      `json:"os"`
	// Warnings carries non-fatal detection problems, surfaced in Diagnostics.
	Warnings []string `json:"warnings,omitempty"`
}

const gib = 1 << 30

// BestGPU returns the adapter with the most usable VRAM, preferring discrete
// cards. The second return value is false when no adapter qualifies.
func (p Profile) BestGPU() (GPU, bool) {
	var best GPU
	found := false
	for _, g := range p.GPUs {
		if !found {
			best, found = g, true
			continue
		}
		// A discrete card always beats an integrated one; among equals, VRAM
		// decides.
		if g.Discrete != best.Discrete {
			if g.Discrete {
				best = g
			}
			continue
		}
		if g.VRAM > best.VRAM {
			best = g
		}
	}
	return best, found
}

// UsableVRAM is the VRAM we are willing to plan around: discrete adapters only,
// with headroom left for the desktop compositor and whatever the user is
// already running.
func (p Profile) UsableVRAM() uint64 {
	g, ok := p.BestGPU()
	if !ok || !g.Discrete || g.VRAM == 0 {
		return 0
	}
	const compositorReserve = 1 * gib
	if g.VRAM <= compositorReserve {
		return 0
	}
	return g.VRAM - compositorReserve
}

// Capability is the tiering verdict plus the reasoning behind it.
type Capability struct {
	Tier Tier `json:"tier"`
	// GPUAcceleration is true when there is enough discrete VRAM to be worth
	// offloading layers.
	GPUAcceleration bool `json:"gpu_acceleration"`
	// MemoryBudget is the bytes of RAM the model and its KV cache may occupy.
	MemoryBudget uint64 `json:"memory_budget"`
	// Threads is the recommended inference thread count.
	Threads int `json:"threads"`
	// MemoryPressure marks a verdict held down by whatever the user happens to
	// be running right now rather than by the machine itself, so the interface
	// can say so instead of implying the PC is too weak.
	MemoryPressure bool `json:"memory_pressure"`
	// Reasons explains the decision for Diagnostics and advanced users.
	Reasons []string `json:"reasons"`
	// Blockers lists conditions that make local inference impossible.
	Blockers []string `json:"blockers,omitempty"`
}

// MinTotalRAM is the amount of installed memory below which no local model is
// worth attempting.
const MinTotalRAM = 4 * gib

// MinFreeStorage is the free space required before we will download weights.
const MinFreeStorage = 6 * gib

// Classify turns a hardware profile into a capability verdict.
//
// The rule that matters: budget from *available* memory, not total. A 16 GB
// machine with 13 GB already committed cannot host a 16 GB-class model, and
// promising one produces exactly the failure-to-load the spec asks us to avoid.
func Classify(p Profile, lowMemoryMode bool) Capability {
	cap := Capability{Threads: 1}

	total := p.Memory.Total
	avail := p.Memory.Available
	if avail == 0 || avail > total {
		avail = total / 2
		cap.Reasons = append(cap.Reasons, "available memory unreadable; assumed half of total")
	}

	// Instantaneous free memory is a snapshot, not a property of the machine: a
	// 32 GB PC with a game open reports a couple of gigabytes free and would
	// otherwise be judged incapable. Windows reclaims cached and standby pages
	// on demand, so assume at least a quarter of installed memory is reachable.
	effective := avail
	if floor := total / 4; effective < floor {
		effective = floor
		cap.MemoryPressure = true
		cap.Reasons = append(cap.Reasons, fmt.Sprintf(
			"only %.1f GB free right now; assuming %.1f GB can be reclaimed",
			float64(avail)/gib, float64(effective)/gib))
	}

	// Never plan to consume every free byte: Windows and the user's other
	// applications need room, or the machine starts swapping and the whole
	// product feels broken.
	budget := uint64(float64(effective) * 0.55)
	if ceiling := uint64(float64(total) * 0.6); budget > ceiling {
		budget = ceiling
	}
	cap.MemoryBudget = budget

	vram := p.UsableVRAM()
	cap.GPUAcceleration = vram >= 4*gib
	if cap.GPUAcceleration {
		g, _ := p.BestGPU()
		cap.Reasons = append(cap.Reasons,
			fmt.Sprintf("%s with %.1f GB usable VRAM", g.Model, float64(vram)/gib))
	}

	// Threads: leave a core for the UI and the rest of the system, and do not
	// count hyperthreads as full cores for a memory-bound workload.
	cores := p.CPU.PhysCores
	if cores <= 0 {
		cores = p.CPU.LogCores / 2
	}
	if cores <= 0 {
		cores = 1
	}
	cap.Threads = cores - 1
	if cap.Threads < 1 {
		cap.Threads = 1
	}
	if cap.Threads > 8 {
		cap.Threads = 8
	}

	if p.Storage.Free > 0 && p.Storage.Free < MinFreeStorage {
		cap.Blockers = append(cap.Blockers,
			fmt.Sprintf("only %.1f GB free on the model volume", float64(p.Storage.Free)/gib))
	}

	switch {
	case lowMemoryMode:
		cap.Tier = TierLightweight
		cap.Reasons = append(cap.Reasons, "low-memory mode requested")
	// Unsupported is a verdict about the machine, never about what happens to
	// be running at this second. Only genuinely small installs land here, and
	// only when the GPU cannot carry the weights either.
	case total > 0 && total < MinTotalRAM && vram < 4*gib:
		cap.Tier = TierUnsupported
		cap.Blockers = append(cap.Blockers,
			fmt.Sprintf("this PC has %.1f GB of memory; Vela needs at least %.0f GB",
				float64(total)/gib, float64(MinTotalRAM)/gib))
	case budget < 2*gib && !cap.GPUAcceleration:
		cap.Tier = TierUnsupported
		cap.Blockers = append(cap.Blockers,
			fmt.Sprintf("only %.1f GB of memory can be spared for the model", float64(budget)/gib))
	case budget < 5*gib:
		cap.Tier = TierLightweight
	case budget < 11*gib:
		cap.Tier = TierBalanced
	case budget < 24*gib:
		cap.Tier = TierAdvanced
	default:
		cap.Tier = TierHigh
	}

	// A strong GPU lifts a memory-constrained machine one step, because the
	// weights live in VRAM instead of competing with the user's RAM.
	if cap.GPUAcceleration && cap.Tier != TierUnsupported && !lowMemoryMode {
		if lifted, ok := liftTier(cap.Tier, vram); ok {
			cap.Reasons = append(cap.Reasons, "raised one tier for GPU offload")
			cap.Tier = lifted
		}
	}

	// A CPU that is already saturated will make even a well-sized model feel
	// slow; note it rather than silently disappointing the user.
	if p.CPU.LoadPercent > 80 {
		cap.Reasons = append(cap.Reasons,
			fmt.Sprintf("CPU already at %.0f%% at detection time", p.CPU.LoadPercent))
	}

	if cap.Tier != TierUnsupported {
		cap.Reasons = append(cap.Reasons,
			fmt.Sprintf("%.1f GB of %.1f GB RAM available", float64(avail)/gib, float64(total)/gib))
	}
	return cap
}

func liftTier(t Tier, vram uint64) (Tier, bool) {
	// Only lift when the VRAM is genuinely large enough to hold the next tier.
	switch t {
	case TierLightweight:
		if vram >= 6*gib {
			return TierBalanced, true
		}
	case TierBalanced:
		if vram >= 10*gib {
			return TierAdvanced, true
		}
	case TierAdvanced:
		if vram >= 20*gib {
			return TierHigh, true
		}
	}
	return t, false
}
