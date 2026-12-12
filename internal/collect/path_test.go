package collect

import "testing"

func TestRedactPath(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"plain page untouched", "/blog/kayak-trip", "/blog/kayak-trip"},
		{"root untouched", "/", "/"},
		{"fulla token redacted", "/fulla/view/abc123XYZ", "/fulla/view/:token"},
		{"trailing segments dropped", "/fulla/view/abc123/checkin", "/fulla/view/:token"},
		{"locale prefix kept", "/sv/fulla/view/abc123", "/sv/fulla/view/:token"},
		{"marker without token", "/fulla/view/", "/fulla/view/:token"},
		{"fulla admin untouched", "/admin/fulla/create", "/admin/fulla/create"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := redactPath(c.in); got != c.want {
				t.Errorf("redactPath(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}
