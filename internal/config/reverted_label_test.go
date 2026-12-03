package config

import (
	"strings"
	"testing"
)

// TestRevertedLabel: reverted_label defaults to the conductor's
// window:reverted like the other outcome labels, is documented in the
// example beside them, and is read when set.
func TestRevertedLabel(t *testing.T) {
	if DefaultMaintenanceWindow().RevertedLabel != "window:reverted" {
		t.Error("reverted_label defaults to window:reverted")
	}
	if !strings.Contains(Example(), "\n# reverted_label = \"window:reverted\"") {
		t.Error("the example lacks reverted_label")
	}
	c, err := Parse([]byte("[reviews]\nrepos = [\"acme/infra\"]\n[workflows.maintenance_window]\nenabled = true\nreverted_label = \"rev\"\n"), "t", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Warnings) != 0 || c.MaintenanceWindow == nil || c.MaintenanceWindow.RevertedLabel != "rev" {
		t.Errorf("reverted_label not read: %+v %v", c.MaintenanceWindow, c.Warnings)
	}
}
