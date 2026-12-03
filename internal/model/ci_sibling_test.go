package model

import (
	"testing"
	"time"
)

// TestClusterCISiblingsOnly: a canceled check gives way only to the same
// check in the same workflow, started near it. A canceled "build" in one
// workflow is not hidden by a passing "build" in another, nor by a pass
// an hour earlier.
func TestClusterCISiblingsOnly(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	in := func(wf string, cx CheckContext, start time.Time) CheckContext {
		cx.StartedAt = start
		cx.Suite = &CheckSuite{WorkflowRun: &SuiteRun{}}
		cx.Suite.WorkflowRun.Workflow.Name = wf
		return cx
	}
	c, _ := ClusterCI(prWithChecks(
		in("Lint", checkRun("build", "COMPLETED", "CANCELLED"), at),
		in("Test", checkRun("build", "COMPLETED", "SUCCESS"), at),
	))
	if len(c.Failed) != 1 {
		t.Errorf("another workflow's build hides nothing: %+v", c)
	}
	c, _ = ClusterCI(prWithChecks(
		in("Test", checkRun("build", "COMPLETED", "CANCELLED"), at.Add(time.Hour)),
		in("Test", checkRun("build", "COMPLETED", "SUCCESS"), at),
	))
	if len(c.Failed) != 1 {
		t.Errorf("a cancel an hour later stands: %+v", c)
	}
	c, _ = ClusterCI(prWithChecks(
		in("Test", checkRun("build", "COMPLETED", "CANCELLED"), at),
		in("Test", checkRun("build", "COMPLETED", "SUCCESS"), at.Add(time.Second)),
	))
	if len(c.Failed) != 0 {
		t.Errorf("a sibling gives way: %+v", c)
	}
}
