package releasepr

import "testing"

// FuzzParseLeases: ParseLeases never panics on any issue body, and
// every lease it returns has a holder.
func FuzzParseLeases(f *testing.F) {
	for _, s := range []string{
		"", leaseBody,
		"<!-- release-lease:begin\n{}\nrelease-lease:end -->",
		`<!-- release-lease:begin {"leases": "x"} release-lease:end -->`,
		`<!-- release-lease:begin {"leases": [1, null, {"repo": 2}, {"repo": "acme/", "holder": "bob", "since": "x"}]} release-lease:end -->`,
		"<!-- release-lease:begin\n<!-- release-lease:begin {\"leases\": []} release-lease:end -->",
	} {
		f.Add(s, "acme", 31)
	}
	f.Fuzz(func(t *testing.T, body, owner string, issue int) {
		got, _ := ParseLeases(body, owner, issue, utc(4, 0))
		for repo, l := range got {
			if l == nil || l.Holder == "" {
				t.Fatalf("lease for %q without a holder: %+v", repo, l)
			}
		}
	})
}
