package ghapi

import (
	"context"
	"testing"
	"time"
)

// TestRunJobsDecodeTheRunnerTheyAskFor: a queued job's labels, its runner
// group and when it was queued decode; runner_name is "" while no runner
// has it (GitHub sends null).
func TestRunJobsDecodeTheRunnerTheyAskFor(t *testing.T) {
	s := newServer(t)
	s.jsonOK("GET", "/repos/acme/infra/actions/runs/77/jobs", `{"total_count":2,"jobs":[`+
		`{"id":701,"run_id":77,"name":"deploy","status":"queued","conclusion":null,"created_at":"2026-11-24T17:30:00Z","started_at":"2026-11-24T17:30:00Z","completed_at":null,"labels":["self-hosted","acme-gpu"],"runner_id":null,"runner_name":null,"runner_group_id":null,"runner_group_name":"gpu-pool","steps":[]},`+
		`{"id":702,"run_id":77,"name":"build","status":"completed","conclusion":"success","created_at":"2026-11-24T17:20:00Z","started_at":"2026-11-24T17:20:05Z","completed_at":"2026-11-24T17:25:00Z","labels":["ubuntu-latest"],"runner_name":"hosted 12","runner_group_name":"hosted runners","steps":[]}]}`)
	jobs, err := s.client(t).RunJobs(context.Background(), infra, 77)
	if err != nil || len(jobs) != 2 {
		t.Fatalf("jobs: %+v %v", jobs, err)
	}
	q := jobs[0]
	if q.Status != "queued" || q.RunnerName != "" || q.RunnerGroupName != "gpu-pool" ||
		len(q.Labels) != 2 || q.Labels[0] != "self-hosted" || q.Labels[1] != "acme-gpu" ||
		!q.CreatedAt.Equal(time.Date(2026, 11, 24, 17, 30, 0, 0, time.UTC)) {
		t.Errorf("queued job: %+v", q)
	}
	if b := jobs[1]; b.RunnerName != "hosted 12" || b.RunnerGroupName != "hosted runners" || len(b.Labels) != 1 {
		t.Errorf("finished job: %+v", b)
	}
}
