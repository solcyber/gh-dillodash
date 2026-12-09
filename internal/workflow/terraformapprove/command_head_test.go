package terraformapprove

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/ghapi/fake"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow/wftest"
)

// TestApproveCommandNeedsAReadHead: /approve <plan-id> is not pinned to a
// commit, so it posts only on a head re-read after the answer. A head
// that can't be read, or one that moved, posts nothing.
func TestApproveCommandNeedsAReadHead(t *testing.T) {
	cfg := testCfg()
	pr := simple("prod/07-warehouse", idA, 0)

	app := approveWith(t, cfg, pr, script{confirms: []bool{true}}, func(*fake.Client) {})
	check(t, "an unread head: nothing posted", len(app.Fake.CommentsPosted) == 0 && len(app.Fake.Approvals) == 0)
	check(t, "an unread head: says so", hasLog(app, "notice:", "couldn't re-read"))

	app = approveWith(t, cfg, pr, script{confirms: []bool{true}}, func(f *fake.Client) {
		f.Fail = map[string]error{"pr_head": &ghapi.Error{Status: 502, Message: "GitHub 502 Bad Gateway"}}
	})
	check(t, "a failed head read: nothing posted", len(app.Fake.CommentsPosted) == 0 && len(app.Fake.Approvals) == 0)
	check(t, "a failed head read: says why", hasLog(app, "notice:", "502"))

	app = approveWith(t, cfg, pr, script{confirms: []bool{true}}, func(f *fake.Client) { f.AnyHead = "pushedafter" })
	check(t, "a moved head: nothing posted", len(app.Fake.CommentsPosted) == 0)
	check(t, "a moved head: says so", hasLog(app, "notice:", "moved from sha1 to pusheda"))

	app = approveWith(t, cfg, pr, script{confirms: []bool{true}}, func(f *fake.Client) { f.AnyHead = "sha1" })
	check(t, "an unmoved head: posted", eq(posted(app), one(3622, "/approve "+idA)))
}

// approveWith is approve with the fake client set up first.
func approveWith(t *testing.T, cfg *config.Config, pr *model.PR, s script, setup func(*fake.Client)) *wftest.App {
	t.Helper()
	app := wftest.New(cfg, "alice")
	setup(app.Fake)
	app.DetailItm = pr
	app.Confirms, app.Prompts, app.Picks = s.confirms, s.prompts, s.picks
	New(cfg.TerraformApprove, cfg.MaintenanceWindow).Approve(app, pr, nil)
	return app
}
