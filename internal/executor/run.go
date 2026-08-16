package executor

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/alexm/vela/internal/intent"
	"github.com/alexm/vela/internal/planner"
	"github.com/alexm/vela/internal/tools"
	"github.com/alexm/vela/internal/web"
)

// Guardrail is the independent check between a plan and the machine.
//
// It re-derives every judgement rather than trusting the plan that reached it.
// The planner is supposed to produce only allowlisted, correctly-classified
// steps; the guardrail is what makes that a checked property instead of a
// convention, so a planner bug cannot become an executed action.
type Guardrail struct {
	// AllowConfirmed marks steps the user has explicitly agreed to.
	AllowConfirmed map[string]bool
}

// Verdict is the guardrail's answer.
type Verdict struct {
	Allowed bool     `json:"allowed"`
	Reasons []string `json:"reasons,omitempty"`
	// NeedsConfirmation lists steps that may run only after the user agrees.
	NeedsConfirmation []string `json:"needs_confirmation,omitempty"`
}

// Check validates a plan.
func (g Guardrail) Check(p planner.Plan) Verdict {
	v := Verdict{Allowed: true}
	reject := func(format string, args ...any) {
		v.Allowed = false
		v.Reasons = append(v.Reasons, fmt.Sprintf(format, args...))
	}

	if p.Blocked != "" {
		reject("the plan was already blocked: %s", p.Blocked)
		return v
	}
	if len(p.Steps) == 0 {
		reject("the plan has no steps")
		return v
	}

	for _, step := range p.Steps {
		tool, ok := tools.Lookup(step.Tool)
		if !ok {
			// The planner should be incapable of this. Checking anyway is the
			// point of having a second layer.
			reject("%q is not a tool Vela has", step.Tool)
			continue
		}
		if tool.Risk == tools.Forbidden {
			reject("%s is not something Vela is allowed to do", tool.Name)
			continue
		}
		// The step carries its own risk label. If it disagrees with the
		// registry, something rewrote it in between and the plan is not
		// trustworthy.
		if step.Risk != tool.Risk {
			reject("%s claims risk %s but is registered as %s",
				tool.Name, step.Risk, tool.Risk)
			continue
		}
		if tool.Confirm && !g.AllowConfirmed[step.Tool] {
			v.NeedsConfirmation = append(v.NeedsConfirmation, step.Tool)
		}
		if !tool.Implemented {
			reject("%s is not implemented yet", tool.Name)
		}
		// Any path already in the arguments must be inside bounds.
		for key, value := range step.Args {
			if s, ok := value.(string); ok && looksLikePath(s) && Forbidden(s) {
				reject("%s would touch a protected location (%s)", tool.Name, key)
			}
		}
	}
	return v
}

func looksLikePath(s string) bool {
	return strings.Contains(s, `\`) || strings.Contains(s, "/")
}

// Result is what running a plan produced.
type Result struct {
	Title   string   `json:"title"`
	Summary string   `json:"summary"`
	Matches []Match  `json:"matches,omitempty"`
	Facts   []Fact   `json:"facts,omitempty"`
	Notes   []string `json:"notes,omitempty"`
	// Verified reports whether the effect was independently confirmed. Nothing
	// is described as done without it.
	Verified bool `json:"verified"`
	// Failed carries the plain-language reason when the run did not succeed.
	Failed string `json:"failed,omitempty"`
}

// Fact is one measured value, for the reporting tools.
type Fact struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Runner executes a checked plan.
type Runner struct {
	// Deadline bounds the whole run.
	Deadline time.Duration
	// Web is set when internet access is enabled. Nil means offline by policy,
	// which is reported as a refusal rather than as a failure.
	Web *web.Client
	// Answer summarises fetched pages. Nil disables web lookups.
	Answer Answerer
	// Language names the language results are written in.
	Language string
}

// Run carries out the plan and verifies what it did.
func (r Runner) Run(ctx context.Context, plan planner.Plan, in intent.Intent) Result {
	if r.Deadline <= 0 {
		r.Deadline = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, r.Deadline)
	defer cancel()

	p := PhrasesFor(r.Language)

	switch in.Kind {
	case intent.SearchFiles, intent.InspectFile, intent.OpenFolder:
		return r.runSearch(ctx, plan, in)
	case intent.DiskUsage:
		return runDiskUsage(p)
	case intent.ListProcesses:
		return runProcesses(in.Process, p)
	case intent.InspectSystem:
		return runSystem(p)
	case intent.CreateFile:
		return Create(firstLocation(in), in.Query, false, p)
	case intent.CreateFolder:
		return Create(firstLocation(in), in.Query, true, p)
	case intent.LaunchApp:
		return Launch(in.Query, p)
	case intent.CloseApp:
		return CloseApp(in.Query, p)
	case intent.GetTime:
		return runTime(p)
	case intent.WebLookup:
		if r.Web == nil || r.Answer == nil {
			return Result{Failed: p.WebOff}
		}
		return WebLookup(ctx, r.Web, r.Answer, in.Query, 2, p)
	}
	return Result{Failed: "Vela has no way to carry that out yet"}
}

func (r Runner) runSearch(ctx context.Context, plan planner.Plan, in intent.Intent) Result {
	p := PhrasesFor(r.Language)
	roots, err := Resolve(in.Locations)
	if err != nil {
		return Result{Failed: err.Error()}
	}
	if len(roots) == 0 {
		return Result{Failed: "none of those places exist on this PC"}
	}

	deadline := time.Duration(0)
	for _, r := range roots {
		if r.Everywhere {
			// Searching every drive legitimately takes longer than looking in
			// one folder, so the budget follows what was asked for.
			deadline = 90 * time.Second
		}
	}
	res := Search(ctx, SearchQuery{
		Deadline:   deadline,
		Roots:      roots,
		Terms:      TermsFrom(in.Query),
		Extensions: in.Extensions,
		MinSize:    minSizeBytes(in),
		WithinDays: in.ModifiedWithinDays,
		Recursive:  true,
	})

	out := Result{Title: plan.Title, Matches: res.Matches}

	// Verification: the search reported paths, so check they are really there
	// before calling the result done. A stale or racing entry must not be
	// presented as a found file.
	confirmed := out.Matches[:0]
	for _, m := range out.Matches {
		if _, err := os.Stat(m.Path); err == nil {
			confirmed = append(confirmed, m)
		}
	}
	out.Matches = confirmed
	out.Verified = true

	switch {
	case len(out.Matches) == 0:
		out.Summary = p.NothingFound
		out.Notes = append(out.Notes, fmt.Sprintf(p.LookedThrough, res.Scanned, res.Elapsed))
	case len(out.Matches) == 1:
		out.Summary = p.FoundIt
	default:
		out.Summary = fmt.Sprintf(p.FoundN, len(out.Matches))
	}

	if res.Skipped > 0 {
		// Never let a permission error masquerade as "not found".
		out.Notes = append(out.Notes, fmt.Sprintf(p.Denied, res.Skipped))
	}
	if res.Truncated {
		out.Notes = append(out.Notes, p.MoreThanShown)
	}
	if res.TimedOut {
		out.Notes = append(out.Notes, p.RanOutOfTime)
		// An incomplete search cannot honestly claim it verified an absence.
		if len(out.Matches) == 0 {
			out.Verified = false
		}
	}
	return out
}

func minSizeBytes(in intent.Intent) int64 {
	switch in.SizeUnit {
	case intent.UnitGB:
		return int64(in.MinSize * 1024 * 1024 * 1024)
	case intent.UnitMB:
		return int64(in.MinSize * 1024 * 1024)
	}
	return 0
}

// firstLocation is where a creation lands.
func firstLocation(in intent.Intent) intent.Location {
	if len(in.Locations) > 0 {
		return in.Locations[0]
	}
	return intent.LocDesktop
}
