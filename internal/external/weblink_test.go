package external

import "testing"

// OpenURL hands the system opener only an http(s) link: xdg-open, open
// and rundll32 run whatever handler another scheme has.
func TestOpenURLRefusesOtherSchemes(t *testing.T) {
	isolate(t)
	calls, _ := fakeRunners(t, map[string]bool{"open": true}, false)
	goos = "darwin"
	for _, link := range []string{"file:///etc/passwd", "javascript:alert(1)", "smb://host/share", "x-custom:run", "https://", "//github.com/acme"} {
		if OpenURL(link) || len(*calls) != 0 {
			t.Errorf("%q: opened: %+v", link, *calls)
		}
	}
	if !OpenURL("http://github.com/acme/infra") || len(*calls) != 1 {
		t.Errorf("an http link opens: %+v", *calls)
	}
}
