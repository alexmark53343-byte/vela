package appstate

import "testing"

func TestLegalTransitionsFollowTheLifecycle(t *testing.T) {
	m := New()
	path := []State{DetectingHW, SelectingModel, LoadingModel, Ready, Thinking,
		Planning, GuardrailCheck, Executing, Verifying, Completed, Ready}
	for _, next := range path {
		if err := m.To(next, ""); err != nil {
			t.Fatalf("expected %s to be reachable: %v", next, err)
		}
	}
	if got, _ := m.State(); got != Ready {
		t.Fatalf("ended in %s, want READY", got)
	}
}

func TestIllegalTransitionIsRejectedAndLeavesStateAlone(t *testing.T) {
	m := New()
	// Executing without ever planning or passing the guardrail is precisely the
	// bug this machine exists to catch.
	if err := m.To(Executing, ""); err == nil {
		t.Fatal("STARTING -> EXECUTING was accepted; it must be rejected")
	}
	if got, _ := m.State(); got != Starting {
		t.Fatalf("state moved to %s after a rejected transition", got)
	}
}

func TestGuardrailCannotBeSkipped(t *testing.T) {
	m := New()
	for _, s := range []State{DetectingHW, SelectingModel, LoadingModel, Ready, Thinking, Planning} {
		if err := m.To(s, ""); err != nil {
			t.Fatalf("setup transition to %s failed: %v", s, err)
		}
	}
	if err := m.To(Executing, ""); err == nil {
		t.Fatal("PLANNING -> EXECUTING was accepted; every plan must pass GUARDRAIL_CHECK")
	}
}

func TestConfirmationIsReachableOnlyFromGuardrail(t *testing.T) {
	for _, from := range All() {
		allowed := CanTransition(from, WaitingConfirm)
		switch from {
		case GuardrailCheck, WaitingConfirm:
			if !allowed {
				t.Errorf("%s should be able to reach WAITING_FOR_CONFIRMATION", from)
			}
		default:
			if allowed {
				t.Errorf("%s must not reach WAITING_FOR_CONFIRMATION directly", from)
			}
		}
	}
}

func TestSameStateIsAlwaysAllowed(t *testing.T) {
	for _, s := range All() {
		if !CanTransition(s, s) {
			t.Errorf("%s -> %s should be a no-op, not an error", s, s)
		}
	}
}

func TestObserversSeeEveryAcceptedTransition(t *testing.T) {
	m := New()
	var seen []Change
	m.Observe(func(c Change) { seen = append(seen, c) })

	_ = m.To(DetectingHW, "reading hardware")
	_ = m.To(Executing, "illegal") // rejected, must not notify

	if len(seen) != 1 {
		t.Fatalf("observer fired %d times, want 1", len(seen))
	}
	if seen[0].From != Starting || seen[0].To != DetectingHW || seen[0].Detail != "reading hardware" {
		t.Fatalf("unexpected change %+v", seen[0])
	}
}

func TestBusyAndTerminalClassification(t *testing.T) {
	busy := map[State]bool{Thinking: true, Planning: true, GuardrailCheck: true,
		WaitingConfirm: true, Executing: true, Verifying: true}
	term := map[State]bool{Completed: true, Failed: true, Cancelled: true}
	for _, s := range All() {
		if s.Busy() != busy[s] {
			t.Errorf("%s.Busy() = %v", s, s.Busy())
		}
		if s.Terminal() != term[s] {
			t.Errorf("%s.Terminal() = %v", s, s.Terminal())
		}
	}
}

func TestEveryStateCanLeadSomewhere(t *testing.T) {
	// A state with no outgoing edges would strand the application there.
	for _, s := range All() {
		if len(transitions[s]) == 0 {
			t.Errorf("state %s has no outgoing transitions", s)
		}
	}
}

func TestEveryStateIsReachableFromStarting(t *testing.T) {
	reached := map[State]bool{Starting: true}
	queue := []State{Starting}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, next := range transitions[cur] {
			if !reached[next] {
				reached[next] = true
				queue = append(queue, next)
			}
		}
	}
	for _, s := range All() {
		if !reached[s] {
			t.Errorf("state %s is unreachable from STARTING", s)
		}
	}
}
