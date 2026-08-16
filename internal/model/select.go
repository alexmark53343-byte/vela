package model

import (
	"fmt"

	"github.com/alexm/vela/internal/hardware"
)

// tierRank orders the capability classes so a selection can be capped.
var tierRank = map[hardware.Tier]int{
	hardware.TierUnsupported: 0,
	hardware.TierLightweight: 1,
	hardware.TierBalanced:    2,
	hardware.TierAdvanced:    3,
	hardware.TierHigh:        4,
}

// Selection is the chosen model plus the reasoning, so an advanced user can
// inspect a decision that a normal user never has to think about.
type Selection struct {
	Model   Model
	Runtime Runtime
	// Reasons explains the choice in plain language.
	Reasons []string
	// Downgraded is set when the machine's tier suggested a larger model than
	// its actual free memory or disk could hold.
	Downgraded bool
	// Blocked explains why no model could be chosen. When it is non-empty the
	// Model is zero and nothing should be downloaded.
	Blocked string
}

// Select chooses the largest model the machine can actually run.
//
// The tier is a ceiling, not a promise: a machine can be classified Advanced by
// its hardware and still, right now, lack the free memory or the free disk to
// hold the Advanced weights. Choosing on the tier alone is how an assistant
// ends up downloading nine gigabytes it cannot load.
func Select(cap hardware.Capability, profile hardware.Profile) Selection {
	sel := Selection{Runtime: RuntimeFor(cap)}

	if cap.Tier == hardware.TierUnsupported {
		sel.Blocked = "this PC cannot run a local AI"
		if len(cap.Blockers) > 0 {
			sel.Blocked = cap.Blockers[0]
		}
		return sel
	}

	ceiling := tierRank[cap.Tier]
	budget := cap.MemoryBudget
	// GPU offload moves the weights into VRAM, so the RAM budget is no longer
	// the only ceiling. Take the larger of the two rather than the sum: the
	// weights live in one place or the other, not both.
	if vram := profile.UsableVRAM(); cap.GPUAcceleration && vram > budget {
		budget = vram
		sel.Reasons = append(sel.Reasons, "sized against video memory, not system memory")
	}

	free := profile.Storage.Free

	var chosen *Model
	for i := range Catalogue {
		m := Catalogue[i]
		if tierRank[m.Tier] > ceiling {
			continue
		}
		if m.MemoryNeed() > budget {
			continue
		}
		// Leave room for the runtime and for the file to be written before it
		// is verified and moved into place.
		if free > 0 && uint64(m.Bytes)+512*1024*1024 > free {
			continue
		}
		chosen = &Catalogue[i]
	}

	if chosen == nil {
		smallest := Smallest()
		switch {
		case free > 0 && uint64(smallest.Bytes)+512*1024*1024 > free:
			sel.Blocked = fmt.Sprintf("not enough free disk space: %s needs %.1f GB",
				smallest.Name, float64(smallest.Bytes)/gib)
		default:
			sel.Blocked = fmt.Sprintf("not enough memory available: even %s needs %.1f GB",
				smallest.Name, float64(smallest.MemoryNeed())/gib)
		}
		return sel
	}

	sel.Model = *chosen
	if tierRank[chosen.Tier] < ceiling {
		sel.Downgraded = true
		sel.Reasons = append(sel.Reasons, fmt.Sprintf(
			"a %s model would not fit in the %.1f GB available, so the next size down was chosen",
			cap.Tier.Label(), float64(budget)/gib))
	}
	if sel.Runtime.GPU {
		sel.Reasons = append(sel.Reasons, "GPU acceleration enabled")
	}
	sel.Reasons = append(sel.Reasons,
		fmt.Sprintf("%s needs about %.1f GB while running", chosen.Name, float64(chosen.MemoryNeed())/gib))
	return sel
}

// Fallback returns the next smaller model, used when the chosen one fails to
// load. The second result is false when there is nothing smaller left to try.
func Fallback(current Model) (Model, bool) {
	for i := range Catalogue {
		if Catalogue[i].ID != current.ID {
			continue
		}
		if i == 0 {
			return Model{}, false
		}
		return Catalogue[i-1], true
	}
	// An unknown model came from somewhere else; drop to the safest option.
	return Smallest(), current.ID != Smallest().ID
}
