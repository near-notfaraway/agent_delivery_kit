// Package delivery_stage defines and evaluates the overall delivery lifecycle.
package delivery_stage

import (
	"fmt"
	"slices"
)

// Check identifies a read-only check implemented by the delivery record layer.
type Check uint8

const (
	DesignReadiness Check = iota
	RequirementApproval
	DesignApproval
	PreparedRepositories
	ControlGraph
	SameTaskGraph
	TerminalTaskGraph
	FinalValidationRound
	CloseoutRecords
	ActiveCorrection
	PreserveFinalAcceptance
)

// Update contains lifecycle facts from a version-checked record and its patch.
type Update struct {
	From, To               string // Stored and proposed stages.
	PreviousResume, Resume string // Stored and proposed resume stages.
	ResumeEdited           bool   // Whether the patch explicitly supplies resume_status.
	Creating               bool   // Whether no record exists yet.
	Archive                bool   // Whether explicit user-confirmed archive evidence was verified.
	DesignChanged          bool   // Whether the design document fields or checks were edited.
	DesignReviewProtected  bool   // Whether the proposed document review status requires protection.
	NewDesignConfirmation  bool   // Whether the patch newly binds confirmation to the current design version.
	ControlChanged         bool   // Whether the control location fields changed.
	GraphActivated         bool   // Task writes have already been enabled for this delivery.
}

// ResumeEffect describes the only stage-specific record mutation.
type ResumeEffect uint8

const (
	KeepResume ResumeEffect = iota
	SaveSource
	ClearResume
)

// state defines outgoing routes, state checks and capabilities independently.
type state struct {
	edges           map[string]transition // Rules specific to each destination.
	rollbacks       []string              // Document revisions, also usable when unblocking.
	enter, exit     []Check               // Checks for transitions into or out of the state.
	maintain        []Check               // Checks for updates that stay in the state.
	onControlChange []Check               // Checks when the control location changes without a transition.
	suspendable     bool                  // Can enter blocked or be its resume destination.
	designProtected bool                  // Requires complete design evidence.
	taskWrites      bool                  // Allows ordinary task writes.
	initGraph       bool                  // Allows creating the initial task graph.
	expectsGraph    bool                  // Missing task graph is a diagnostic in this state.
}

// transition pairs path-specific checks with a record effect.
type transition struct {
	checks []Check      // Checks only required for this path.
	resume ResumeEffect // Resume metadata to change after all checks pass.
}

// definitions indexes the stage rules by their persisted names.
type definitions map[string]state

// Apply validates an update and returns the record effect to apply on success.
// The caller holds the delivery lock and persists the result with history.
func Apply(u Update, check func(Check) error) (ResumeEffect, error) {
	return lifecycle.apply(u, check)
}

// apply resolves the route before running source, edge and destination checks.
func (m definitions) apply(u Update, check func(Check) error) (ResumeEffect, error) {
	edge, err := m.route(u)
	if err != nil {
		return KeepResume, err
	}
	source, dest := m[u.From], m[u.To]
	changing := !u.Creating && u.From != u.To
	if changing {
		if err := runChecks(source.exit, check); err != nil {
			return KeepResume, err
		}
	}
	if u.Archive {
		return edge.resume, nil
	}
	if u.ControlChanged && u.GraphActivated {
		if err := check(SameTaskGraph); err != nil {
			return KeepResume, err
		}
	}
	if err := runChecks(edge.checks, check); err != nil {
		return KeepResume, err
	}
	resume := u.Resume
	if edge.resume == SaveSource {
		resume = u.From
	}
	protected := dest.designProtected || (u.To == "blocked" && m[resume].designProtected) || u.DesignReviewProtected
	if (changing && dest.designProtected) || u.NewDesignConfirmation || (protected && (u.Creating || u.DesignChanged)) {
		if err := check(DesignReadiness); err != nil {
			return KeepResume, err
		}
	}
	if changing {
		if err := runChecks(dest.enter, check); err != nil {
			return KeepResume, err
		}
	} else if !u.Creating {
		if err := runChecks(dest.maintain, check); err != nil {
			return KeepResume, err
		}
	}
	if !changing && u.ControlChanged {
		if err := runChecks(dest.onControlChange, check); err != nil {
			return KeepResume, err
		}
	}
	return edge.resume, nil
}

// route handles dynamic suspension and recovery, then looks up ordinary edges.
func (m definitions) route(u Update) (transition, error) {
	source, fromKnown := m[u.From]
	dest, toKnown := m[u.To]
	if !toKnown || (!u.Creating && !fromKnown) {
		return transition{}, fmt.Errorf("delivery_transition: cannot move from %q to %q", u.From, u.To)
	}
	switch {
	case u.Creating:
		if u.To != "init" || u.Resume != "" {
			return transition{}, fmt.Errorf("delivery_transition: new deliveries must start at init without resume_status")
		}
	case u.From == u.To:
		if u.PreviousResume != u.Resume {
			return transition{}, fmt.Errorf("delivery_transition: resume_status cannot change within the same stage")
		}
	case u.Archive:
		// The adapter verifies the explicit archive evidence before selecting this route.
	case u.To == "blocked":
		if !source.suspendable {
			return transition{}, fmt.Errorf("delivery_transition: cannot suspend stage %q", u.From)
		}
		if u.Resume != "" && u.Resume != u.From {
			return transition{}, fmt.Errorf("delivery_transition: resume_status must be %q when entering blocked", u.From)
		}
		return transition{resume: SaveSource}, nil
	case u.From == "blocked":
		saved := m[u.PreviousResume]
		if (u.ResumeEdited && u.Resume != "") || !dest.suspendable ||
			(u.To != u.PreviousResume && !slices.Contains(saved.rollbacks, u.To)) {
			return transition{}, fmt.Errorf("delivery_transition: resume_status is %q; cannot resume to %q", u.PreviousResume, u.To)
		}
		return transition{resume: ClearResume}, nil
	default:
		edge, allowed := source.edges[u.To]
		if u.To == "" || u.Resume != "" || (!allowed && !slices.Contains(source.rollbacks, u.To)) {
			return transition{}, fmt.Errorf("delivery_transition: cannot move from %q to %q", u.From, u.To)
		}
		return edge, nil
	}
	return transition{}, nil
}

func runChecks(checks []Check, check func(Check) error) error {
	for _, id := range checks {
		if err := check(id); err != nil {
			return err
		}
	}
	return nil
}
