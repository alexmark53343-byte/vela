package planner

import (
	"testing"

	"github.com/alexm/vela/internal/intent"
	"github.com/alexm/vela/internal/tools"
)

func TestEveryPlannedStepIsOnTheAllowlist(t *testing.T) {
	// The executor will refuse anything else, so a plan that contains it is a
	// promise the product cannot keep.
	cases := []intent.Intent{
		{Kind: intent.SearchFiles, Query: "minecraft", Locations: []intent.Location{intent.LocAppData}},
		{Kind: intent.OpenFolder, Query: "downloads"},
		{Kind: intent.InspectFile, Query: "crash.log"},
		{Kind: intent.DiskUsage},
		{Kind: intent.LargestFolder, Locations: []intent.Location{intent.LocUserProfile}},
		{Kind: intent.ListProcesses},
		{Kind: intent.ListProcesses, Process: "chrome.exe"},
		{Kind: intent.InspectSystem},
	}
	for _, in := range cases {
		p := Build(in)
		if p.Blocked != "" {
			t.Errorf("%s was blocked: %s", in.Kind, p.Blocked)
			continue
		}
		if len(p.Steps) == 0 {
			t.Errorf("%s produced no steps", in.Kind)
		}
		for _, s := range p.Steps {
			if _, ok := tools.Lookup(s.Tool); !ok {
				t.Errorf("%s planned %q, which is not a registered tool", in.Kind, s.Tool)
			}
		}
	}
}

func TestUnknownIntentProducesNoSteps(t *testing.T) {
	p := Build(intent.Intent{Kind: intent.Unknown, Reason: "not understood"})
	if len(p.Steps) != 0 {
		t.Fatalf("an unknown intent produced %d steps", len(p.Steps))
	}
	if p.Blocked == "" {
		t.Error("a blocked plan must say why")
	}
}

func TestOneStepPerPlaceToSearch(t *testing.T) {
	p := Build(intent.Intent{
		Kind: intent.SearchFiles, Query: "config",
		Locations: []intent.Location{intent.LocAppData, intent.LocUserProfile},
	})
	searches := 0
	for _, s := range p.Steps {
		if s.Tool == "search_files" {
			searches++
		}
	}
	if searches != 2 {
		t.Errorf("%d search steps for two places, want 2", searches)
	}
}

func TestSizeFilterIsConvertedOnce(t *testing.T) {
	p := Build(intent.Intent{
		Kind: intent.SearchFiles, Query: "video",
		Locations: []intent.Location{intent.LocVideos},
		MinSize:   2, SizeUnit: intent.UnitGB,
	})
	var got any
	for _, s := range p.Steps {
		if s.Tool == "search_files" {
			got = s.Args["min_size"]
		}
	}
	// The executor works in bytes; converting here keeps the arithmetic out of
	// every tool that would otherwise repeat it.
	if got != int64(2*1024*1024*1024) {
		t.Errorf("min_size = %v, want 2 GB in bytes", got)
	}
}

func TestReadOnlyPlansNeedNoConfirmation(t *testing.T) {
	for _, in := range []intent.Intent{
		{Kind: intent.DiskUsage},
		{Kind: intent.ListProcesses},
		{Kind: intent.InspectSystem},
		{Kind: intent.SearchFiles, Query: "x", Locations: []intent.Location{intent.LocDocuments}},
	} {
		p := Build(in)
		if p.NeedsConfirmation {
			t.Errorf("%s asks for confirmation but only reads state", in.Kind)
		}
		if p.HighestRisk != tools.Safe {
			t.Errorf("%s is rated %s but only reads state", in.Kind, p.HighestRisk)
		}
	}
}

func TestPlanIsNotRunnableWhenAToolIsMissing(t *testing.T) {
	// A plan whose steps cannot be carried out must say so, rather than showing
	// a list that looks ready to go.
	tools.SetImplementedForTest("get_disk_usage", false)
	t.Cleanup(func() { tools.SetImplementedForTest("get_disk_usage", true) })

	p := Build(intent.Intent{Kind: intent.DiskUsage})
	if p.Runnable {
		t.Error("the plan claims it can run while its only tool is unimplemented")
	}
	if len(p.Notes) == 0 {
		t.Error("an unrunnable plan should say so in its notes")
	}
}

func TestMarkingAToolImplementedMakesThePlanRunnable(t *testing.T) {
	tools.MarkImplemented("get_disk_usage")

	p := Build(intent.Intent{Kind: intent.DiskUsage})
	if !p.Runnable {
		t.Error("every step is implemented but the plan is still not runnable")
	}
	for _, s := range p.Steps {
		if !s.Available {
			t.Errorf("step %s is still marked unavailable", s.Tool)
		}
	}
}

func TestTrivialPlansAreNotWorthShowing(t *testing.T) {
	// The specification asks for the step list only on complex actions.
	if !Build(intent.Intent{Kind: intent.DiskUsage}).Trivial() {
		t.Error("a single safe lookup should count as trivial")
	}
	multi := Build(intent.Intent{Kind: intent.InspectSystem})
	if multi.Trivial() {
		t.Error("a three-step plan should not count as trivial")
	}
}

func TestPlanNamingAMissingToolIsBlockedNotShipped(t *testing.T) {
	var p Plan
	p.add("no_such_tool", "does not exist", nil)
	if p.Blocked == "" {
		t.Fatal("planning an unregistered tool must block the plan")
	}
	if len(p.Steps) != 0 {
		t.Error("steps survived a blocked plan")
	}
}

func TestRiskyToolsAlwaysCarryConfirmation(t *testing.T) {
	// Enforced at registration too, but checked here because it is the property
	// the whole confirmation system depends on.
	for _, tool := range tools.All() {
		if tool.Risk != tools.Safe && !tool.Confirm {
			t.Errorf("%s is %s but does not require confirmation", tool.Name, tool.Risk)
		}
	}
}

func TestEveryToolCanBeVerified(t *testing.T) {
	for _, tool := range tools.All() {
		if !tool.Verify {
			t.Errorf("%s declares no verification; its result could never be confirmed", tool.Name)
		}
	}
}
