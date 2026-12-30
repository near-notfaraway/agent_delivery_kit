package delivery_stage

import (
	"maps"
	"slices"
)

var (
	requirementRollback = []string{"analyzing_requirement"}
	documentRollbacks   = []string{"analyzing_requirement", "designing"}
)

// lifecycle lists allowed destinations and their checks for each stage.
var lifecycle = definitions{
	"init":                        {edges: map[string]transition{"analyzing_requirement": {}}, suspendable: true},
	"analyzing_requirement":       {edges: map[string]transition{"awaiting_requirement_review": {}}, suspendable: true},
	"awaiting_requirement_review": {edges: map[string]transition{"requirement_confirmed": {}}, suspendable: true, rollbacks: requirementRollback},
	"requirement_confirmed":       {edges: map[string]transition{"designing": {}}, suspendable: true, rollbacks: requirementRollback, enter: []Check{RequirementApproval}},
	"designing":                   {edges: map[string]transition{"awaiting_design_review": {}}, suspendable: true, rollbacks: requirementRollback},
	"awaiting_design_review":      {edges: map[string]transition{"design_confirmed": {}}, suspendable: true, designProtected: true, rollbacks: documentRollbacks},
	"design_confirmed":            {edges: map[string]transition{"preparing_repos": {}}, suspendable: true, designProtected: true, rollbacks: documentRollbacks, enter: []Check{RequirementApproval, DesignApproval}},
	"preparing_repos":             {edges: map[string]transition{"repos_ready": {}}, suspendable: true, designProtected: true, rollbacks: documentRollbacks, enter: []Check{RequirementApproval, DesignApproval}},
	"repos_ready":                 {edges: map[string]transition{"preparing_control": {}}, suspendable: true, designProtected: true, rollbacks: documentRollbacks, enter: []Check{PreparedRepositories}},
	"preparing_control":           {edges: map[string]transition{"control_ready": {}}, suspendable: true, designProtected: true, rollbacks: documentRollbacks, initGraph: true},
	"control_ready":               {edges: map[string]transition{"developing": {}}, suspendable: true, designProtected: true, rollbacks: documentRollbacks, taskWrites: true, expectsGraph: true, enter: []Check{ControlGraph}, onControlChange: []Check{ControlGraph}},
	"developing":                  {edges: map[string]transition{"verifying": {}}, suspendable: true, designProtected: true, rollbacks: documentRollbacks, taskWrites: true, expectsGraph: true, enter: []Check{SameTaskGraph}},
	"verifying":                   {edges: map[string]transition{"completed": {}, "developing": {}}, suspendable: true, designProtected: true, rollbacks: documentRollbacks, expectsGraph: true, enter: []Check{SameTaskGraph, TerminalTaskGraph}, onControlChange: []Check{SameTaskGraph}},
	"completed":                   {edges: map[string]transition{"developing": {checks: []Check{ActiveCorrection}}, "verifying": {checks: []Check{ActiveCorrection}}}, designProtected: true, expectsGraph: true, enter: []Check{FinalValidationRound, SameTaskGraph, TerminalTaskGraph, CloseoutRecords}, maintain: []Check{PreserveFinalAcceptance}},
	"blocked":                     {},
}

// AllowsTaskWrites reports whether ordinary task writes are allowed in stage.
func AllowsTaskWrites(stage string) bool { return lifecycle[stage].taskWrites }

// KnownStages returns the identifiers accepted by the lifecycle.
func KnownStages() []string { return slices.Sorted(maps.Keys(lifecycle)) }

// IsCurrentStage reports whether a name belongs to the current lifecycle.
func IsCurrentStage(stage string) bool {
	_, ok := lifecycle[stage]
	return ok
}

// IsRecordedStage accepts retired stage names only for reading historical events.
func IsRecordedStage(stage string) bool {
	switch stage {
	case "awaiting_confirmation", "awaiting_code_review", "releasing":
		return true
	default:
		return IsCurrentStage(stage)
	}
}

// AllowsJobInit reports whether the initial graph can be created in stage.
func AllowsJobInit(stage string) bool { return lifecycle[stage].initGraph }

// ExpectsTaskGraph reports whether a missing graph should be diagnosed.
func ExpectsTaskGraph(stage, resume string) bool {
	if stage == "blocked" {
		return lifecycle[resume].suspendable && lifecycle[resume].expectsGraph
	}
	return lifecycle[stage].expectsGraph
}
