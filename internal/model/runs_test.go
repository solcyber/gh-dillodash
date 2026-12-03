package model

import (
	"testing"
	"time"
)

func wfRun(path, status, conclusion string) WorkflowRun {
	return WorkflowRun{Name: path, Path: path, Status: status, Conclusion: conclusion}
}

// TestLatestPerWorkflowIdleGivesWay: two runs of one workflow started
// together, one canceled by its concurrency group: the one that ran
// counts, whichever the API lists first.
func TestLatestPerWorkflowIdleGivesWay(t *testing.T) {
	cases := []struct {
		name string
		in   []WorkflowRun
		want string
	}{
		{"canceled listed first", []WorkflowRun{wfRun("gate.yml", "completed", "cancelled"), wfRun("gate.yml", "completed", "success")}, "success"},
		{"canceled listed second", []WorkflowRun{wfRun("gate.yml", "completed", "success"), wfRun("gate.yml", "completed", "cancelled")}, "success"},
		{"skipped gives way", []WorkflowRun{wfRun("gate.yml", "completed", "skipped"), wfRun("gate.yml", "completed", "failure")}, "failure"},
		{"a lone canceled run stands", []WorkflowRun{wfRun("gate.yml", "completed", "cancelled")}, "cancelled"},
		{"the newest run that ran wins", []WorkflowRun{wfRun("gate.yml", "completed", "failure"), wfRun("gate.yml", "completed", "success")}, "failure"},
	}
	for _, c := range cases {
		got := LatestPerWorkflow(c.in, nil, 0)
		if len(got) != 1 || got[0].Conclusion != c.want {
			t.Errorf("%s: got %+v, want one run concluding %s", c.name, got, c.want)
		}
	}
}

func TestLatestPerWorkflowKeyAndFilter(t *testing.T) {
	in := []WorkflowRun{
		wfRun("ci.yml", "completed", "success"),
		{Name: "lint", Status: "in_progress"}, // no path: keyed by name
		wfRun("deploy.yml", "completed", "failure"),
		wfRun("ci.yml", "completed", "failure"),
	}
	got := LatestPerWorkflow(in, func(r WorkflowRun) bool { return r.Path != "deploy.yml" }, 0)
	if len(got) != 2 || got[0].Path != "ci.yml" || got[0].Conclusion != "success" || got[1].Name != "lint" {
		t.Errorf("got %+v", got)
	}
}

// TestLatestPerWorkflowSiblingWindow: with a window, a run canceled long
// after the one that passed (a hung job, a timeout) stands.
func TestLatestPerWorkflowSiblingWindow(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	late := wfRun("ci.yml", "completed", "cancelled")
	late.CreatedAt = at.Add(time.Hour)
	early := wfRun("ci.yml", "completed", "success")
	early.CreatedAt = at
	if got := LatestPerWorkflow([]WorkflowRun{late, early}, nil, SiblingWindow); got[0].Conclusion != "cancelled" {
		t.Errorf("a late cancel stands: %+v", got)
	}
	late.CreatedAt = at.Add(time.Second)
	if got := LatestPerWorkflow([]WorkflowRun{late, early}, nil, SiblingWindow); got[0].Conclusion != "success" {
		t.Errorf("a sibling gives way: %+v", got)
	}
}
