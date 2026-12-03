package model

import "testing"

// TestClusterCICanceledDuplicate: a check run canceled beside another run
// of the same check that passed is not a failure; a lone canceled run
// still is.
func TestClusterCICanceledDuplicate(t *testing.T) {
	c, ok := ClusterCI(prWithChecks(
		checkRun("schema-gate", "COMPLETED", "CANCELLED"),
		checkRun("schema-gate", "COMPLETED", "SUCCESS"),
		checkRun("lint", "COMPLETED", "SUCCESS"),
	))
	if !ok || len(c.Failed) != 0 || c.Glyphs != "++" {
		t.Errorf("canceled duplicate: %+v ok=%v", c, ok)
	}
	c, ok = ClusterCI(prWithChecks(
		checkRun("schema-gate", "COMPLETED", "CANCELLED"),
		checkRun("lint", "COMPLETED", "SUCCESS"),
	))
	if !ok || len(c.Failed) != 1 || c.Failed[0] != "schema-gate" {
		t.Errorf("lone canceled run: %+v ok=%v", c, ok)
	}
}
