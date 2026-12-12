package origin

import (
	"context"
	"testing"
)

func TestOperatorForMatchesOnDotBoundary(t *testing.T) {
	cases := map[string]string{
		"crawl-66-249-66-1.googlebot.com":   "Google",
		"msnbot-157-55-39-1.search.msn.com": "Microsoft",
		"17-241-75-1.applebot.apple.com":    "Apple",
		"5-255-253-1.spider.yandex.com":     "Yandex",
		// Not ours: a lookalike domain must not match. Without the leading dot
		// in the suffix table this would pass as Google.
		"notgooglebot.com":                    "",
		"googlebot.com.evil.example":          "",
		"ec2-3-1-2-3.compute-1.amazonaws.com": "",
		"":                                    "",
	}
	for name, want := range cases {
		if got := operatorFor(name); got != want {
			t.Errorf("operatorFor(%q) = %q, want %q", name, got, want)
		}
	}
}

// An address with no PTR is an ordinary outcome, not an error, and must not
// claim verification.
func TestLookupUnresolvableAddress(t *testing.T) {
	r := New()
	// RFC 5737 documentation range: guaranteed not to be routed or resolvable.
	res := r.Lookup(context.Background(), "192.0.2.1")
	if res.Verified {
		t.Errorf("unresolvable address reported as verified: %+v", res)
	}
	if res.Operator != "" {
		t.Errorf("unresolvable address claimed operator %q", res.Operator)
	}
}

func TestLookupRejectsNonAddresses(t *testing.T) {
	r := New()
	for _, bad := range []string{"", "   ", "not-an-ip", "999.999.999.999", "example.com"} {
		res := r.Lookup(context.Background(), bad)
		if res.PTR != "" || res.Verified || res.Operator != "" {
			t.Errorf("Lookup(%q) returned %+v, want zero Result", bad, res)
		}
	}
}

// The cache must return the same answer without re-resolving, and must not
// grow without bound.
func TestLookupCaches(t *testing.T) {
	r := New()
	first := r.Lookup(context.Background(), "192.0.2.2")
	second := r.Lookup(context.Background(), "192.0.2.2")
	if first != second {
		t.Errorf("cached lookup differed: %+v vs %+v", first, second)
	}
	r.mu.RLock()
	n := len(r.cache)
	r.mu.RUnlock()
	if n != 1 {
		t.Errorf("cache holds %d entries after one distinct address, want 1", n)
	}
}
