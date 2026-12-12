package collect

import (
	"strings"
	"testing"
)

func TestFilterQuery(t *testing.T) {
	long := strings.Repeat("x", 300)
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"empty", "", ""},
		{"campaign params kept", "utm_source=news&utm_medium=email", "utm_medium=email&utm_source=news"},
		{"password fields dropped", "new-password=a&confirm-password=a", ""},
		{"token dropped, tag kept", "token=abc&tag=kayaks", "tag=kayaks"},
		{"click ids dropped", "fbclid=IwAR1&ved=2ah&ref=mastodon", "ref=mastodon"},
		{"long value capped", "utm_campaign=" + long, "utm_campaign=" + strings.Repeat("x", maxQueryValueLen)},
		{"bad escape drops everything", "utm_source=%zz&token=abc", ""},
		{"keys are case-sensitive", "UTM_SOURCE=x", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := filterQuery(c.raw); got != c.want {
				t.Errorf("filterQuery(%q) = %q, want %q", c.raw, got, c.want)
			}
		})
	}
}
