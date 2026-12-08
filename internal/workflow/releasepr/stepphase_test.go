package releasepr

// Test-only helpers: production code never calls these.

// StepPhase is the phase a step name belongs to.
func StepPhase(name string) string { return stepPhaseAfter(name, PhaseSetup) }
