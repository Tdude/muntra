// Package origin turns a bot's IP address into something checkable.
//
// A User-Agent is self-reported and forging one is free, so "GPTBot visited"
// is a claim, not a fact. Forward-confirmed reverse DNS (FCrDNS) is the
// standard way to test it:
//
//  1. PTR lookup on the IP           -> a hostname
//  2. A/AAAA lookup on that hostname -> a set of addresses
//  3. the original IP must be in that set
//
// Step 3 is what makes it sound. Anyone can point a PTR record at
// "googlebot.com", but only whoever controls googlebot.com's forward DNS can
// make it resolve back. Google, Microsoft and Apple all document this as the
// way to verify their crawlers.
//
// The PTR name is worth keeping even when verification fails or no operator
// matches: "ec2-…compute-1.amazonaws.com" does not prove the client is who it
// says, but it does say which network it came from, which is usually the
// question being asked.
package origin

import (
	"context"
	"net"
	"strings"
	"sync"
	"time"
)

// Result is what we learned about one address.
type Result struct {
	// PTR is the reverse DNS name, without the trailing dot. Empty when the
	// address has no PTR record, which is itself common and informative.
	PTR string
	// Verified is true only when FCrDNS passed AND the PTR name belongs to a
	// known operator. FCrDNS alone proves the name is legitimately that
	// address's; it does not say whose crawler it is.
	Verified bool
	// Operator is the operator proven by the PTR name, e.g. "Google". Empty
	// when the name matches none of the known suffixes. Compare it against the
	// operator claimed in the User-Agent: a mismatch means one of them lies.
	Operator string
}

// operatorDomains maps a PTR suffix to the operator that controls it.
//
// Only suffixes whose owners publish FCrDNS as their verification method are
// listed. The large AI crawlers (OpenAI, Anthropic, Perplexity) publish IP
// range files instead of relying on PTR, so they are deliberately absent:
// claiming to verify them here would be inventing a guarantee. Their PTR name
// is still recorded, it simply does not set Verified.
var operatorDomains = map[string]string{
	".googlebot.com":         "Google",
	".google.com":            "Google",
	".googleusercontent.com": "Google",
	".search.msn.com":        "Microsoft",
	".applebot.apple.com":    "Apple",
	".crawl.yahoo.net":       "Yahoo",
	".yandex.ru":             "Yandex",
	".yandex.net":            "Yandex",
	".yandex.com":            "Yandex",
	".crawl.baidu.com":       "Baidu",
	".crawl.baidu.jp":        "Baidu",
	".fbsv.net":              "Meta",
	".facebook.com":          "Meta",
	".instagram.com":         "Meta",
	".twttr.com":             "X",
	".linkedin.com":          "LinkedIn",
	".duckduckgo.com":        "DuckDuckGo",
	".seznam.cz":             "Seznam",
	".ahrefs.com":            "Ahrefs",
	".semrush.com":           "Semrush",
	".petalsearch.com":       "Huawei",
}

type cacheEntry struct {
	result    Result
	expiresAt time.Time
}

// Resolver performs cached FCrDNS lookups.
//
// Cached because a crawl is many requests from a handful of addresses: without
// a cache every page a bot fetches would cost two DNS round trips. Failures
// are cached too, for a shorter time, so an address with no PTR is not retried
// on every single request.
type Resolver struct {
	mu       sync.RWMutex
	cache    map[string]cacheEntry
	ttl      time.Duration
	failTTL  time.Duration
	timeout  time.Duration
	resolver *net.Resolver
}

func New() *Resolver {
	return &Resolver{
		cache:    make(map[string]cacheEntry),
		ttl:      12 * time.Hour,
		failTTL:  30 * time.Minute,
		timeout:  2 * time.Second,
		resolver: net.DefaultResolver,
	}
}

// maxCacheEntries bounds memory. A crawl hits from few addresses, so this is
// generous; when exceeded the cache is dropped wholesale rather than evicted
// cleverly, because rebuilding it costs only the next lookup.
const maxCacheEntries = 10000

// Lookup resolves one address. It never returns an error: an address we cannot
// resolve is a normal outcome, recorded as an empty PTR rather than a failure.
func (r *Resolver) Lookup(ctx context.Context, ip string) Result {
	ip = strings.TrimSpace(ip)
	if ip == "" || net.ParseIP(ip) == nil {
		return Result{}
	}

	now := time.Now()
	r.mu.RLock()
	entry, ok := r.cache[ip]
	r.mu.RUnlock()
	if ok && now.Before(entry.expiresAt) {
		return entry.result
	}

	res := r.resolve(ctx, ip)

	ttl := r.ttl
	if res.PTR == "" {
		ttl = r.failTTL
	}
	r.mu.Lock()
	if len(r.cache) >= maxCacheEntries {
		r.cache = make(map[string]cacheEntry, 128)
	}
	r.cache[ip] = cacheEntry{result: res, expiresAt: now.Add(ttl)}
	r.mu.Unlock()

	return res
}

func (r *Resolver) resolve(ctx context.Context, ip string) Result {
	lookupCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	names, err := r.resolver.LookupAddr(lookupCtx, ip)
	if err != nil || len(names) == 0 {
		return Result{}
	}
	name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(names[0])), ".")
	if name == "" {
		return Result{}
	}

	res := Result{PTR: name}

	operator := operatorFor(name)
	if operator == "" {
		// No operator claim to confirm. The name still stands as the origin.
		return res
	}

	// Forward-confirm: the name must resolve back to the address it came from.
	// Without this step the PTR is worthless, since it is set by whoever
	// controls the IP's reverse zone.
	fwdCtx, fwdCancel := context.WithTimeout(ctx, r.timeout)
	defer fwdCancel()
	addrs, err := r.resolver.LookupHost(fwdCtx, name)
	if err != nil {
		return res
	}
	target := net.ParseIP(ip)
	for _, a := range addrs {
		if parsed := net.ParseIP(a); parsed != nil && parsed.Equal(target) {
			res.Verified = true
			res.Operator = operator
			return res
		}
	}
	// PTR claimed an operator but forward DNS did not agree. Keep the name,
	// withhold the verification: this is exactly the forgery case.
	return res
}

// operatorFor returns the operator owning a PTR name, or "".
func operatorFor(name string) string {
	for suffix, operator := range operatorDomains {
		// Suffix match on a dot boundary, so "notgooglebot.com" cannot match
		// ".googlebot.com".
		if strings.HasSuffix(name, suffix) || name == strings.TrimPrefix(suffix, ".") {
			return operator
		}
	}
	return ""
}
