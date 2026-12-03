package config

import (
	"strings"
	"testing"
)

// TestRevertedLabel: reverted_label is optional (default "", unused),
// documented in the example beside the other outcome labels, and read
// when set.
func TestRevertedLabel(t *testing.T) {
	if DefaultMaintenanceWindow().RevertedLabel != "" {
		t.Error("reverted_label defaults to unused")
	}
	if !strings.Contains(Example(), "\n# reverted_label = \"\"") {
		t.Error("the example lacks reverted_label")
	}
	c, err := Parse([]byte("[reviews]\nrepos = [\"acme/infra\"]\n[workflows.maintenance_window]\nenabled = true\nreverted_label = \"window:reverted\"\n"), "t", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Warnings) != 0 || c.MaintenanceWindow == nil || c.MaintenanceWindow.RevertedLabel != "window:reverted" {
		t.Errorf("reverted_label not read: %+v %v", c.MaintenanceWindow, c.Warnings)
	}
}
