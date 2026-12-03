package selfupdate

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// TestAttestPinsTheTag: the attestation check names the release workflow
// on the tag being installed, so an older signed binary attached to a
// newer release does not verify.
func TestAttestPinsTheTag(t *testing.T) {
	m := newMachine(t)
	body := []byte("new binary v1.5.4")
	res := m.installer(&fakeDL{body: body}, nil).Install(context.Background(), release("v1.5.4", body), "v1.5.2")
	if res.Err != nil {
		t.Fatalf("install: %v", res.Err)
	}
	if len(m.ran) == 0 {
		t.Fatal("no attestation check ran")
	}
	argv := m.ran[0]
	i := slices.Index(argv, "--cert-identity")
	if i < 0 || i+1 >= len(argv) || !strings.HasSuffix(argv[i+1], "/.github/workflows/release.yml@refs/tags/v1.5.4") {
		t.Errorf("argv = %q, want --cert-identity pinned to v1.5.4", argv)
	}
	if slices.Contains(argv, "--signer-workflow") {
		t.Errorf("gh refuses --signer-workflow beside --cert-identity: %q", argv)
	}
}
