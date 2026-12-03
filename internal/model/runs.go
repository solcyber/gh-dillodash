package model

import "time"

// RunIdle is a completed run that did nothing to show: canceled, or
// every job skipped.
func RunIdle(r WorkflowRun) bool {
	return r.Status == "completed" && (r.Conclusion == "cancelled" || r.Conclusion == "skipped") // GitHub's spelling
}

// LatestPerWorkflow is the newest run of each workflow in runs (newest
// first, as the Actions API lists them), keyed by the workflow's file
// (Path), else its name, in first-seen order. keep, when not nil, picks
// which runs count at all.
//
// An idle run (canceled, or every job skipped) gives way to an older run
// of the same workflow that did something. A commit's CI often holds
// such a pair: a concurrency group that canceled one of two runs started
// together, a re-run, or a workflow_run deploy whose run for a pull
// request's CI skips every job. Counting the idle run would show a
// canceled duplicate as a failure beside the run that passed.
//
// within, when not 0, is how close the two must have been created for
// the idle one to give way (SiblingWindow for a CI cluster): a run
// canceled long after another (a hung job, a timeout) is a signal of its
// own there. 0 lets an idle run give way to any older one that did
// something (a tier's deploy chip, where a re-run keeps its run).
func LatestPerWorkflow(runs []WorkflowRun, keep func(WorkflowRun) bool, within time.Duration) []WorkflowRun {
	best := map[string]int{}
	var out []WorkflowRun
	for _, r := range runs {
		if keep != nil && !keep(r) {
			continue
		}
		k := r.Path
		if k == "" {
			k = r.Name
		}
		i, seen := best[k]
		switch {
		case !seen:
			best[k] = len(out)
			out = append(out, r)
		case RunIdle(out[i]) && !RunIdle(r) && (within == 0 || absDur(out[i].CreatedAt.Sub(r.CreatedAt)) <= within):
			out[i] = r
		}
	}
	return out
}
