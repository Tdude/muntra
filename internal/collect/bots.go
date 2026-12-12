package collect

import (
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Tdude/muntra/internal/event"
	"github.com/Tdude/muntra/internal/geo"
	"github.com/Tdude/muntra/internal/store"
)

// redisBotKeyPattern is a second queue, drained by the flush worker into
// bot_events. Separate from muntra:events: so a bot flood can never delay or
// corrupt human pageview flushing.
const redisBotKeyPattern = "muntra:bots:"

// Bot categories. Kept coarse on purpose: the useful question is "who is
// reading this, and roughly why", not a taxonomy.
const (
	CatAICrawler = "ai_crawler" // harvesting a training/RAG corpus, no human attached
	CatAIAgent   = "ai_agent"   // acting for a person, right now
	CatSearch    = "search"     // classic search indexing
	CatSEO       = "seo"        // SEO and marketing tooling
	CatSocial    = "social"     // link unfurlers / preview fetchers
	CatOther     = "other"
)

// botSignature maps a lowercase User-Agent substring to its family, operator
// and category. Order matters: the first match wins, so put specific tokens
// before generic ones (Google-Extended before Googlebot, for instance).
type botSignature struct {
	token    string
	name     string
	operator string
	category string
}

// Known agents, most specific first. This is the honest-bot list: anything
// here is self-declaring. Bots that spoof a browser UA are not detectable
// this way and are not meant to be.
var botSignatures = []botSignature{
	// --- AI crawlers: corpus building, no human attached ---
	{"gptbot", "gptbot", "OpenAI", CatAICrawler},
	{"oai-searchbot", "oai-searchbot", "OpenAI", CatSearch},
	{"chatgpt-user", "chatgpt-user", "OpenAI", CatAIAgent},
	{"claudebot", "claudebot", "Anthropic", CatAICrawler},
	{"claude-web", "claude-web", "Anthropic", CatAIAgent},
	{"claude-user", "claude-user", "Anthropic", CatAIAgent},
	{"claude-searchbot", "claude-searchbot", "Anthropic", CatSearch},
	{"anthropic-ai", "anthropic-ai", "Anthropic", CatAICrawler},
	{"perplexitybot", "perplexitybot", "Perplexity", CatAICrawler},
	{"perplexity-user", "perplexity-user", "Perplexity", CatAIAgent},
	{"google-extended", "google-extended", "Google", CatAICrawler},
	{"googleother", "googleother", "Google", CatAICrawler},
	{"applebot-extended", "applebot-extended", "Apple", CatAICrawler},
	{"meta-externalagent", "meta-externalagent", "Meta", CatAICrawler},
	{"meta-externalfetcher", "meta-externalfetcher", "Meta", CatAIAgent},
	{"facebookbot", "facebookbot", "Meta", CatAICrawler},
	{"bytespider", "bytespider", "ByteDance", CatAICrawler},
	{"amazonbot", "amazonbot", "Amazon", CatAICrawler},
	{"ccbot", "ccbot", "Common Crawl", CatAICrawler},
	{"cohere-ai", "cohere-ai", "Cohere", CatAICrawler},
	{"diffbot", "diffbot", "Diffbot", CatAICrawler},
	{"youbot", "youbot", "You.com", CatAICrawler},
	{"mistralai-user", "mistralai-user", "Mistral", CatAIAgent},
	{"timpibot", "timpibot", "Timpi", CatAICrawler},
	{"omgili", "omgili", "Webz.io", CatAICrawler},

	// --- Classic search ---
	{"googlebot", "googlebot", "Google", CatSearch},
	{"bingbot", "bingbot", "Microsoft", CatSearch},
	{"duckduckbot", "duckduckbot", "DuckDuckGo", CatSearch},
	{"yandexbot", "yandexbot", "Yandex", CatSearch},
	{"baiduspider", "baiduspider", "Baidu", CatSearch},
	{"applebot", "applebot", "Apple", CatSearch},
	{"slurp", "yahoo-slurp", "Yahoo", CatSearch},
	{"qwantbot", "qwantbot", "Qwant", CatSearch},
	{"mojeekbot", "mojeekbot", "Mojeek", CatSearch},
	{"seznambot", "seznambot", "Seznam", CatSearch},

	// --- SEO and monitoring tooling ---
	{"ahrefsbot", "ahrefsbot", "Ahrefs", CatSEO},
	{"semrushbot", "semrushbot", "Semrush", CatSEO},
	{"mj12bot", "mj12bot", "Majestic", CatSEO},
	{"dotbot", "dotbot", "Moz", CatSEO},
	{"screaming frog", "screaming-frog", "Screaming Frog", CatSEO},
	{"dataforseo", "dataforseobot", "DataForSEO", CatSEO},
	{"petalbot", "petalbot", "Huawei", CatSEO},
	{"uptimerobot", "uptimerobot", "UptimeRobot", CatSEO},
	{"pingdom", "pingdom", "Pingdom", CatSEO},

	// --- Social / link unfurlers ---
	{"facebookexternalhit", "facebookexternalhit", "Meta", CatSocial},
	{"twitterbot", "twitterbot", "X", CatSocial},
	{"linkedinbot", "linkedinbot", "LinkedIn", CatSocial},
	{"slackbot", "slackbot", "Slack", CatSocial},
	{"discordbot", "discordbot", "Discord", CatSocial},
	{"telegrambot", "telegrambot", "Telegram", CatSocial},
	{"whatsapp", "whatsapp", "Meta", CatSocial},
	{"redditbot", "redditbot", "Reddit", CatSocial},

	// --- Generic tooling, last so specific names win ---
	{"headlesschrome", "headless-chrome", "", CatOther},
	{"python-requests", "python-requests", "", CatOther},
	{"scrapy", "scrapy", "", CatOther},
	{"go-http-client", "go-http-client", "", CatOther},
	{"libwww-perl", "libwww-perl", "", CatOther},
	{"curl/", "curl", "", CatOther},
	{"wget/", "wget", "", CatOther},
	{"axios/", "axios", "", CatOther},
	{"node-fetch", "node-fetch", "", CatOther},
	{"http.rb", "http.rb", "", CatOther},
	{"okhttp", "okhttp", "", CatOther},
}

// ClassifyBot returns the family, operator and category for a User-Agent.
// An unrecognised but bot-shaped UA still returns a category so it can be
// counted; an empty UA is treated as a bot, matching isBot().
func ClassifyBot(ua string) (name, operator, category string) {
	lower := strings.ToLower(strings.TrimSpace(ua))
	if lower == "" {
		return "unknown", "", CatOther
	}
	for _, sig := range botSignatures {
		if strings.Contains(lower, sig.token) {
			return sig.name, sig.operator, sig.category
		}
	}
	// Unrecognised. Keep a coarse family so the dashboard can still group it,
	// rather than discarding a visit we know was automated.
	switch {
	case strings.Contains(lower, "bot"):
		return "unknown-bot", "", CatOther
	case strings.Contains(lower, "crawler"), strings.Contains(lower, "spider"):
		return "unknown-crawler", "", CatOther
	}
	return "unknown", "", CatOther
}

// LooksLikeBot is the cheap pre-filter used when we only have a UA string and
// no parsed structure. Deliberately broad: a false positive costs one extra
// row in a table nobody bills on, a false negative loses the visit entirely.
func LooksLikeBot(ua string) bool {
	lower := strings.ToLower(strings.TrimSpace(ua))
	if lower == "" {
		return true
	}
	if strings.Contains(lower, "bot") ||
		strings.Contains(lower, "crawler") ||
		strings.Contains(lower, "spider") {
		return true
	}
	for _, sig := range botSignatures {
		if strings.Contains(lower, sig.token) {
			return true
		}
	}
	return false
}

// NewBotHandler serves POST /collect/bot: a report from a trusted server that
// a bot requested a page.
//
// Why this exists: /collect is reached by the tracker JavaScript, and crawlers
// do not run JavaScript, so the overwhelming majority of bot traffic never
// touches it. The SvelteKit hook sees every HTML request, including crawlers,
// and forwards the ones that look automated here.
//
// Authenticated with a shared secret, NOT an Origin allowlist: the caller is a
// server, so there is no meaningful Origin, and without the secret anyone
// could inflate another tenant's bot numbers.
func NewBotHandler(r *store.Redis, g *geo.Resolver, allowedSites map[string]bool, ingestToken string) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		if ingestToken == "" {
			http.Error(w, "bot ingest not configured", http.StatusServiceUnavailable)
			return
		}
		if !bearerEquals(req.Header.Get("Authorization"), ingestToken) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		req.Body = http.MaxBytesReader(w, req.Body, maxBodyBytes)
		var in event.BotIncoming
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		if in.SiteID == "" || !allowedSites[in.SiteID] {
			http.Error(w, "unknown site", http.StatusForbidden)
			return
		}

		// The caller already pre-filtered, but it is the cheap filter; re-check
		// here so a miswired app cannot fill the table with human visits.
		if !LooksLikeBot(in.UserAgent) {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		name, operator, category := ClassifyBot(in.UserAgent)

		// The bot's own address, forwarded by the reporting server. Falling
		// back to clientIP would geolocate the app container, not the bot,
		// which is why the earlier version left country empty.
		botIP := strings.TrimSpace(in.IP)
		if net.ParseIP(botIP) == nil {
			botIP = ""
		}

		country := truncate(in.Country, 2)
		if country == "" && botIP != "" {
			country = g.Country(botIP)
		}

		e := event.BotEvent{
			SiteID:         in.SiteID,
			BotName:        name,
			Operator:       operator,
			Category:       category,
			UserAgent:      truncate(in.UserAgent, 512),
			Country:        country,
			Contact:        truncate(in.Contact, 254),
			SignatureAgent: truncate(in.SignatureAgent, 254),
			Source:         "server",
			IP:             botIP,
			CreatedAt:      time.Now().UTC(),
		}
		if u, err := url.Parse(in.URL); err == nil && u.Path != "" {
			e.URLPath = redactPath(u.Path)
		} else {
			e.URLPath = "/"
		}

		if err := enqueueBot(req, r, e); err != nil {
			slog.Error("collect: bot redis push failed", "err", err)
			http.Error(w, "internal", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// enqueueBot pushes one bot visit onto the per-site bot queue.
func enqueueBot(req *http.Request, r *store.Redis, e event.BotEvent) error {
	payload, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return r.Client().LPush(req.Context(), redisBotKeyPattern+e.SiteID, payload).Err()
}

// bearerEquals compares an Authorization header against the expected token in
// constant time for its length, and tolerates a missing "Bearer " prefix.
func bearerEquals(header, want string) bool {
	got := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(header), "Bearer"))
	if got == "" || len(got) != len(want) {
		return false
	}
	var diff byte
	for i := 0; i < len(want); i++ {
		diff |= got[i] ^ want[i]
	}
	return diff == 0
}
