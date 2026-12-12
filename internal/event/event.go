package event

import "time"

// Incoming is what the tracker JS POSTs to /collect.
type Incoming struct {
	SiteID     string         `json:"site_id"`
	URL        string         `json:"url"`
	Referrer   string         `json:"referrer"`
	Screen     string         `json:"screen"`
	Viewport   string         `json:"viewport"`
	Timezone   string         `json:"timezone"`
	PixelRatio float64        `json:"pixel_ratio"`
	Language   string         `json:"language"`
	Title      string         `json:"title"`
	Name       string         `json:"name"`
	Data       map[string]any `json:"data"`
}

// BotIncoming is what a trusted server (the SvelteKit hook) POSTs to
// /collect/bot. Unlike Incoming this never comes from a browser, so it is
// authenticated with a shared secret rather than an Origin allowlist, and it
// carries the original visitor's User-Agent rather than the caller's.
type BotIncoming struct {
	SiteID string `json:"site_id"`
	URL    string `json:"url"`
	// UserAgent of the bot that made the page request, forwarded verbatim.
	UserAgent string `json:"user_agent"`
	// Contact is the RFC 9110 From: header, if the client sent one.
	Contact string `json:"contact,omitempty"`
	// SignatureAgent is the Web Bot Auth Signature-Agent header, if present.
	SignatureAgent string `json:"signature_agent,omitempty"`
	// IP is the bot's own address, forwarded by the reporting server. Required
	// for anything useful: the TCP connection carrying this report comes from
	// the app container, so Muntra cannot see the bot's address itself.
	// Used for geolocation and for forward-confirmed reverse DNS.
	IP string `json:"ip,omitempty"`
	// Country may be supplied when the caller already resolved it; otherwise
	// Muntra resolves it from IP above.
	Country string `json:"country,omitempty"`
}

// BotEvent is what we LPUSH to the bot queue and COPY into bot_events.
type BotEvent struct {
	SiteID         string `json:"site_id"`
	URLPath        string `json:"url_path"`
	BotName        string `json:"bot_name,omitempty"`
	Operator       string `json:"operator,omitempty"`
	Category       string `json:"category,omitempty"`
	UserAgent      string `json:"user_agent,omitempty"`
	Country        string `json:"country,omitempty"`
	Contact        string `json:"contact,omitempty"`
	SignatureAgent string `json:"signature_agent,omitempty"`
	Source         string `json:"source"`
	// IP is stored raw for bot rows only; see schema/0006_bot_origins.sql for
	// why this one table is exempt from the no-raw-IP rule.
	IP string `json:"ip,omitempty"`
	// PTR, Verified and VerifiedOperator are filled by the flush worker, off
	// the request path, because DNS is far too slow to do during ingest.
	PTR              string    `json:"ptr,omitempty"`
	Verified         bool      `json:"verified,omitempty"`
	VerifiedOperator string    `json:"verified_operator,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

// Enriched is what we LPUSH to Redis (and eventually COPY into raw_events).
type Enriched struct {
	SiteID           string         `json:"site_id"`
	VisitorHash      string         `json:"visitor_hash"`
	SessionHash      string         `json:"session_hash"`
	URLPath          string         `json:"url_path"`
	URLQuery         string         `json:"url_query,omitempty"`
	ReferrerDomain   string         `json:"referrer_domain,omitempty"`
	ReferrerPath     string         `json:"referrer_path,omitempty"`
	UABrowser        string         `json:"ua_browser,omitempty"`
	UABrowserVersion string         `json:"ua_browser_version,omitempty"`
	UAOS             string         `json:"ua_os,omitempty"`
	UAOSVersion      string         `json:"ua_os_version,omitempty"`
	UADevice         string         `json:"ua_device,omitempty"`
	Country          string         `json:"country,omitempty"`
	Language         string         `json:"language,omitempty"`
	Screen           string         `json:"screen,omitempty"`
	Viewport         string         `json:"viewport,omitempty"`
	Timezone         string         `json:"timezone,omitempty"`
	PixelRatio       float64        `json:"pixel_ratio,omitempty"`
	EventName        string         `json:"event_name"`
	EventData        map[string]any `json:"event_data,omitempty"`
	CreatedAt        time.Time      `json:"created_at"`
}
