// Package appstate holds Vela's explicit lifecycle state machine.
//
// The specification is deliberate about this: no scattered booleans. Every
// transition is declared, illegal transitions are rejected, and observers are
// notified so the UI never has to infer what the core is doing.
package appstate

import (
	"fmt"
	"sync"
)

// State is a node in the application lifecycle.
type State string

const (
	Starting         State = "STARTING"
	DetectingHW      State = "DETECTING_HARDWARE"
	SelectingModel   State = "SELECTING_MODEL"
	DownloadingModel State = "DOWNLOADING_MODEL"
	VerifyingModel   State = "VERIFYING_MODEL"
	LoadingModel     State = "LOADING_MODEL"
	Ready            State = "READY"
	Thinking         State = "THINKING"
	Planning         State = "PLANNING"
	GuardrailCheck   State = "GUARDRAIL_CHECK"
	WaitingConfirm   State = "WAITING_FOR_CONFIRMATION"
	Executing        State = "EXECUTING"
	Verifying        State = "VERIFYING"
	Completed        State = "COMPLETED"
	Failed           State = "FAILED"
	Fallback         State = "FALLBACK"
	Cancelled        State = "CANCELLED"
)

// All lists every state, in lifecycle order.
func All() []State {
	return []State{
		Starting, DetectingHW, SelectingModel, DownloadingModel, VerifyingModel,
		LoadingModel, Ready, Thinking, Planning, GuardrailCheck, WaitingConfirm,
		Executing, Verifying, Completed, Failed, Fallback, Cancelled,
	}
}

// transitions is the allowed edge set. Anything absent is a bug, not a
// runtime condition.
var transitions = map[State][]State{
	Starting:         {DetectingHW, Failed},
	DetectingHW:      {SelectingModel, Failed},
	SelectingModel:   {DownloadingModel, LoadingModel, Failed},
	DownloadingModel: {VerifyingModel, Failed, Cancelled},
	VerifyingModel:   {LoadingModel, DownloadingModel, Failed},
	LoadingModel:     {Ready, Fallback, Failed},
	// Ready is the resting state; a request leaves it and everything comes back.
	Ready:          {Thinking, LoadingModel, SelectingModel, DownloadingModel, Failed},
	Thinking:       {Planning, Failed, Cancelled, Fallback},
	Planning:       {GuardrailCheck, Failed, Cancelled},
	GuardrailCheck: {Executing, WaitingConfirm, Failed, Cancelled},
	WaitingConfirm: {Executing, Cancelled, Failed},
	Executing:      {Verifying, Failed, Cancelled},
	Verifying:      {Completed, Failed},
	Completed:      {Ready, Thinking},
	Failed:         {Ready, Thinking, Fallback},
	Fallback:       {SelectingModel, LoadingModel, Ready, Failed},
	Cancelled:      {Ready, Thinking},
}

// Terminal reports whether s ends a request cycle.
func (s State) Terminal() bool {
	switch s {
	case Completed, Failed, Cancelled:
		return true
	}
	return false
}

// Busy reports whether a request is currently in flight.
func (s State) Busy() bool {
	switch s {
	case Thinking, Planning, GuardrailCheck, WaitingConfirm, Executing, Verifying:
		return true
	}
	return false
}

// CanTransition reports whether from -> to is a declared edge.
func CanTransition(from, to State) bool {
	if from == to {
		return true
	}
	for _, s := range transitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

// Change describes a completed transition.
type Change struct {
	From   State
	To     State
	Detail string
}

// Machine is a concurrency-safe holder of the current state.
type Machine struct {
	mu        sync.RWMutex
	state     State
	detail    string
	observers []func(Change)
}

// New returns a machine parked in STARTING.
func New() *Machine { return &Machine{state: Starting} }

// State returns the current state and its human-readable detail.
func (m *Machine) State() (State, string) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.state, m.detail
}

// Observe registers a callback fired after each accepted transition. Callbacks
// run outside the lock so an observer may read the machine.
func (m *Machine) Observe(fn func(Change)) {
	m.mu.Lock()
	m.observers = append(m.observers, fn)
	m.mu.Unlock()
}

// To attempts a transition. It returns an error for undeclared edges rather
// than silently accepting them, which is what turns a logic bug into a caught
// bug.
func (m *Machine) To(next State, detail string) error {
	m.mu.Lock()
	prev := m.state
	if !CanTransition(prev, next) {
		m.mu.Unlock()
		return fmt.Errorf("illegal state transition %s -> %s", prev, next)
	}
	m.state = next
	m.detail = detail
	observers := append([]func(Change){}, m.observers...)
	m.mu.Unlock()

	change := Change{From: prev, To: next, Detail: detail}
	for _, fn := range observers {
		fn(change)
	}
	return nil
}
