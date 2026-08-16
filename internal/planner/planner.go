// Package planner turns a validated intent into an ordered list of tool calls.
//
// The planner is the last place where a request is still an idea. It decides
// what would actually have to happen, in what order, and whether any of it
// needs the user's agreement — and it refuses to produce a plan whose steps
// Vela cannot really carry out.
package planner

import (
	"fmt"
	"strconv"

	"github.com/alexm/vela/internal/intent"
	"github.com/alexm/vela/internal/tools"
)

// State is where a step has got to. The panel renders these as the ○ ● ✓ marks
// from the specification's plan view.
type State string

const (
	Pending State = "pending"
	Active  State = "active"
	Done    State = "done"
	Failed  State = "failed"
	Skipped State = "skipped"
)

// Step is one tool call.
type Step struct {
	Tool string `json:"tool"`
	// Label is what the user reads.
	Label string         `json:"label"`
	Args  map[string]any `json:"args,omitempty"`
	Risk  tools.Risk     `json:"risk"`
	// Confirm means this step cannot run until the user agrees.
	Confirm bool  `json:"confirm"`
	Verify  bool  `json:"verify"`
	State   State `json:"state"`
	// Available reports whether the executor can run this step today.
	Available bool `json:"available"`
}

// Plan is the whole ordered sequence.
type Plan struct {
	Title string `json:"title"`
	Steps []Step `json:"steps"`
	// NeedsConfirmation is true when any step requires agreement.
	NeedsConfirmation bool `json:"needs_confirmation"`
	// HighestRisk is the worst risk in the plan, which decides how the
	// confirmation is worded.
	HighestRisk tools.Risk `json:"highest_risk"`
	// Blocked explains why no plan could be made. When set, Steps is empty.
	Blocked string `json:"blocked,omitempty"`
	// Runnable is false when the plan is sound but the executor cannot carry it
	// out yet. The distinction matters: one is Vela's limit, the other is a
	// refusal.
	Runnable bool `json:"runnable"`
	// Notes carries planning decisions worth showing under "Show details".
	Notes []string `json:"notes,omitempty"`
}

// Trivial reports whether the plan is too simple to be worth showing.
//
// The specification is explicit that the step list is for complex actions: a
// single safe lookup should just happen.
func (p Plan) Trivial() bool {
	return len(p.Steps) <= 1 && !p.NeedsConfirmation
}

// Build converts an intent into a plan.
func Build(in intent.Intent) Plan {
	p := Plan{HighestRisk: tools.Safe}

	switch in.Kind {
	case intent.Unknown:
		p.Blocked = in.Reason
		if p.Blocked == "" {
			p.Blocked = "Vela did not understand the request"
		}
		return p

	case intent.SearchFiles:
		p.Title = searchTitle(in)
		// Searching every named place is one step each, so the panel can show
		// progress through them rather than one opaque wait.
		for _, loc := range in.Locations {
			p.add("search_files", "Search "+locationLabel(loc), map[string]any{
				"location":    string(loc),
				"query":       in.Query,
				"extensions":  in.Extensions,
				"recursive":   in.Recursive,
				"min_size":    sizeInBytes(in),
				"within_days": in.ModifiedWithinDays,
			})
		}
		p.add("inspect_folder", "Confirm what was found", nil)

	case intent.OpenFolder:
		p.Title = "Open a folder"
		if in.Query != "" {
			p.add("search_folders", fmt.Sprintf("Find %q", in.Query), map[string]any{
				"query": in.Query, "locations": in.Locations,
			})
		}
		p.add("open_folder", "Open it", map[string]any{"query": in.Query})

	case intent.InspectFile:
		p.Title = "Look at a file"
		p.add("search_files", fmt.Sprintf("Find %q", in.Query),
			map[string]any{"query": in.Query, "locations": in.Locations})
		p.add("inspect_file", "Read its details", nil)

	case intent.DiskUsage:
		p.Title = "Check disk space"
		p.add("get_disk_usage", "Read free and used space", nil)

	case intent.LargestFolder:
		p.Title = "Find what is using space"
		for _, loc := range in.Locations {
			p.add("measure_folder_sizes", "Measure "+locationLabel(loc),
				map[string]any{"location": string(loc)})
		}

	case intent.ListProcesses:
		p.Title = "Check what is running"
		if in.Process != "" {
			p.add("inspect_process", "Inspect "+in.Process,
				map[string]any{"process": in.Process})
		} else {
			p.add("get_running_processes", "List running programs", nil)
		}

	case intent.CreateFile:
		p.Title = "Create " + strconv.Quote(in.Query)
		p.add("create_file", "Create "+strconv.Quote(in.Query)+" in "+locationLabel(firstLoc(in)),
			map[string]any{"name": in.Query, "location": string(firstLoc(in))})

	case intent.CreateFolder:
		p.Title = "Create folder " + strconv.Quote(in.Query)
		p.add("create_folder", "Create folder "+strconv.Quote(in.Query)+" in "+locationLabel(firstLoc(in)),
			map[string]any{"name": in.Query, "location": string(firstLoc(in))})

	case intent.LaunchApp:
		p.Title = "Open " + strconv.Quote(in.Query)
		p.add("launch_application", "Open "+strconv.Quote(in.Query),
			map[string]any{"name": in.Query})

	case intent.CloseApp:
		p.Title = "Close " + strconv.Quote(in.Query)
		p.add("stop_process", "Close "+strconv.Quote(in.Query),
			map[string]any{"name": in.Query})

	case intent.GetTime:
		p.Title = "Time and date"
		p.add("get_time", "Read the clock", nil)

	case intent.WebLookup:
		p.Title = "Look up " + strconv.Quote(in.Query)
		p.add("web_search", "Search the web for "+strconv.Quote(in.Query),
			map[string]any{"query": in.Query})
		p.add("read_web_page", "Read the best results", nil)

	case intent.InspectSystem:
		p.Title = "Check this PC"
		p.add("get_cpu_usage", "Read processor load", nil)
		p.add("get_memory_usage", "Read memory use", nil)
		p.add("get_gpu_usage", "Read graphics load", nil)

	default:
		p.Blocked = "Vela has no plan for that yet"
		return p
	}

	if len(p.Steps) == 0 {
		p.Blocked = "there was nothing to do"
		return p
	}
	return p.finish()
}

// add appends a step, refusing anything that is not on the allowlist.
//
// A step naming a tool that does not exist is a bug in the planner, and it must
// surface as a blocked plan rather than as a call the executor later rejects.
func (p *Plan) add(tool, label string, args map[string]any) {
	t, ok := tools.Lookup(tool)
	if !ok {
		p.Blocked = fmt.Sprintf("Vela tried to plan an action it does not have (%s)", tool)
		p.Steps = nil
		return
	}
	if p.Blocked != "" {
		return
	}
	if t.Risk == tools.Forbidden {
		p.Blocked = "that would need something Vela is not allowed to do"
		p.Steps = nil
		return
	}
	p.Steps = append(p.Steps, Step{
		Tool: t.Name, Label: label, Args: args,
		Risk: t.Risk, Confirm: t.Confirm, Verify: t.Verify,
		State: Pending, Available: t.Implemented,
	})
}

// finish computes the plan-level properties once every step is in.
func (p Plan) finish() Plan {
	unavailable := 0
	for _, s := range p.Steps {
		if s.Confirm {
			p.NeedsConfirmation = true
		}
		if s.Risk.Level() > p.HighestRisk.Level() {
			p.HighestRisk = s.Risk
		}
		if !s.Available {
			unavailable++
		}
	}

	p.Runnable = unavailable == 0
	if !p.Runnable {
		p.Notes = append(p.Notes, fmt.Sprintf(
			"%d of %d steps are not wired up yet, so nothing will be run",
			unavailable, len(p.Steps)))
	}
	return p
}

func searchTitle(in intent.Intent) string {
	if in.Query != "" {
		return fmt.Sprintf("Find %q", in.Query)
	}
	if len(in.Extensions) > 0 {
		return "Find " + in.Extensions[0] + " files"
	}
	return "Find files"
}

// sizeInBytes converts the intent's size filter into the unit the executor
// works in. Doing it once here keeps the conversion out of every tool.
func sizeInBytes(in intent.Intent) int64 {
	switch in.SizeUnit {
	case intent.UnitGB:
		return int64(in.MinSize * 1024 * 1024 * 1024)
	case intent.UnitMB:
		return int64(in.MinSize * 1024 * 1024)
	}
	return 0
}

func locationLabel(l intent.Location) string {
	switch l {
	case intent.LocUserProfile:
		return "your user folder"
	case intent.LocAppData:
		return "application data"
	case intent.LocDocuments:
		return "Documents"
	case intent.LocDownloads:
		return "Downloads"
	case intent.LocDesktop:
		return "the Desktop"
	case intent.LocPictures:
		return "Pictures"
	case intent.LocVideos:
		return "Videos"
	case intent.LocProgramFiles:
		return "installed programs"
	case intent.LocAllDrives:
		return "every drive"
	}
	return string(l)
}

// firstLoc is where a creation lands. The validator guarantees at least one.
func firstLoc(in intent.Intent) intent.Location {
	if len(in.Locations) > 0 {
		return in.Locations[0]
	}
	return intent.LocDesktop
}
