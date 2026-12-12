package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"time"
)

// Bot reporting reads bot_events, never raw_events. The two tables are kept
// apart on purpose (see schema/0005_bot_events.sql): nothing here can change a
// human number, and nothing in the human endpoints counts a bot.

// botBreakdownFields whitelists groupable columns. Values are interpolated
// into SQL, so this map is the only thing standing between a query param and
// the query; never build a column name from input.
var botBreakdownFields = map[string]string{
	"url":      "url_path",
	"name":     "bot_name",
	"operator": "operator",
	"category": "category",
	"country":  "country",
	"source":   "source",
	// Origin. `ip` is the exact address; `ptr` is usually the more readable
	// answer to "where from", since one crawler rotates through many addresses
	// under a single reverse-DNS domain.
	"ip":  "ip",
	"ptr": "ptr",
	// The operator proven by reverse DNS, as opposed to the one claimed in the
	// User-Agent above.
	"verified_operator": "verified_operator",
}

// BotsBreakdown serves GET /api/bots/breakdown?by=url|name|operator|category|country|source
// and returns the same {x,y} shape as /api/breakdown, so dashboard code can
// render either with one component.
func (h *Handler) BotsBreakdown(w http.ResponseWriter, r *http.Request) {
	p, err := h.parseRange(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	col, ok := botBreakdownFields[r.URL.Query().Get("by")]
	if !ok {
		http.Error(w, "unknown 'by' value", http.StatusBadRequest)
		return
	}
	limit := parseBreakdownLimit(r.URL.Query().Get("limit"))
	// `col` is whitelisted above; safe to interpolate.
	q := fmt.Sprintf(`
		SELECT %s AS x, COUNT(*) AS y
		FROM bot_events
		WHERE site_id = $1
		  AND created_at >= $2
		  AND created_at < $3
		  AND %s IS NOT NULL
		  AND %s <> ''
		GROUP BY %s
		ORDER BY y DESC
		LIMIT $4
	`, col, col, col, col)

	rows, err := h.pg.Pool().Query(r.Context(), q, p.site, p.from, p.to, limit)
	if err != nil {
		slog.Error("api: bots breakdown query failed", "err", err)
		http.Error(w, "query failed", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	items := []BreakdownItem{}
	for rows.Next() {
		var x string
		var y uint64
		if err := rows.Scan(&x, &y); err != nil {
			slog.Error("api: bots breakdown scan failed", "err", err)
			continue
		}
		items = append(items, BreakdownItem{X: x, Y: y})
	}
	writeJSON(w, items)
}

// BotHistoryPoint is one bucket of the long-range bot series.
type BotHistoryPoint struct {
	// Bucket is "2026-10-24" for daily or "2026-10" for monthly.
	Bucket         string `json:"bucket"`
	Visits         uint64 `json:"visits"`
	VerifiedVisits uint64 `json:"verified_visits"`
	// Bots is how many distinct families were seen in the bucket.
	Bots uint64 `json:"bots"`
}

// BotsHistory serves GET /api/bots/history?unit=day|month.
//
// Reads bots_daily, not bot_events, and that is the whole point: raw bot rows
// are deleted on a schedule, so any question spanning more than a few months
// has to be answered from the permanent aggregate. This is the endpoint for
// "how does this October compare with last October".
//
// Optional `name` narrows to one bot family.
func (h *Handler) BotsHistory(w http.ResponseWriter, r *http.Request) {
	p, err := h.parseRange(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Whitelisted, then interpolated: never build a date_trunc unit from input.
	unit := "day"
	format := "YYYY-MM-DD"
	if r.URL.Query().Get("unit") == "month" {
		unit = "month"
		format = "YYYY-MM"
	}

	name := r.URL.Query().Get("name")
	q := fmt.Sprintf(`
		SELECT
			to_char(date_trunc('%s', day), '%s') AS bucket,
			COALESCE(SUM(visits), 0)             AS visits,
			COALESCE(SUM(verified_visits), 0)    AS verified_visits,
			COUNT(DISTINCT bot_name)             AS bots
		FROM bots_daily
		WHERE site_id = $1
		  AND day >= $2::date
		  AND day <= $3::date
		  AND ($4 = '' OR bot_name = $4)
		GROUP BY 1
		ORDER BY 1
	`, unit, format)

	rows, err := h.pg.Pool().Query(r.Context(), q, p.site, p.from, p.to, name)
	if err != nil {
		slog.Error("api: bots history query failed", "err", err)
		http.Error(w, "query failed", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	points := []BotHistoryPoint{}
	for rows.Next() {
		var pt BotHistoryPoint
		if err := rows.Scan(&pt.Bucket, &pt.Visits, &pt.VerifiedVisits, &pt.Bots); err != nil {
			slog.Error("api: bots history scan failed", "err", err)
			continue
		}
		points = append(points, pt)
	}
	writeJSON(w, points)
}

// BotVisitor is one identified bot family in the summary.
type BotVisitor struct {
	Name     string `json:"name"`
	Operator string `json:"operator,omitempty"`
	Category string `json:"category,omitempty"`
	Visits   uint64 `json:"visits"`
	// Contact is whatever the operator volunteered in a From: header. Almost
	// always empty; that is the expected outcome, not a bug.
	Contact string `json:"contact,omitempty"`
	// SignatureAgent is set when the client signed its requests (Web Bot Auth).
	SignatureAgent string `json:"signature_agent,omitempty"`
	LastSeen       string `json:"last_seen,omitempty"`
	// Verified counts visits whose reverse DNS forward-confirmed the operator
	// the User-Agent claimed. Compare against Visits: a family with visits but
	// no verified ones is either an operator that does not publish FCrDNS
	// (most AI crawlers) or something pretending to be one.
	Verified uint64 `json:"verified"`
	// Origins is the distinct reverse-DNS names this family arrived from, most
	// recent first, capped. The practical answer to "where is it from".
	Origins []string `json:"origins,omitempty"`
	// DistinctIPs is how many addresses this family used in the window.
	DistinctIPs uint64 `json:"distinct_ips"`
}

// BotsSummaryResponse is the payload behind the admin "Bots" panel.
type BotsSummaryResponse struct {
	Total uint64 `json:"total"`
	// Identified counts visits whose UA matched a known signature.
	Identified uint64 `json:"identified"`
	// WithContact counts visits that volunteered a From: address. The point of
	// surfacing it is to show how rarely anyone does.
	WithContact uint64 `json:"with_contact"`
	// VerifiedTotal counts visits proven by forward-confirmed reverse DNS.
	// total - VerifiedTotal is the share taken purely on the User-Agent's word.
	VerifiedTotal uint64       `json:"verified_total"`
	Bots          []BotVisitor `json:"bots"`
}

// BotsSummary serves GET /api/bots/summary: the headline numbers plus one row
// per bot family, newest activity first within the window.
func (h *Handler) BotsSummary(w http.ResponseWriter, r *http.Request) {
	p, err := h.parseRange(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	limit := parseBreakdownLimit(r.URL.Query().Get("limit"))

	// array_agg over the distinct PTR names gives the origins directly; the
	// FILTER keeps NULLs out so a family with no reverse DNS yields an empty
	// array rather than a list of nothings.
	const q = `
		SELECT
			COALESCE(bot_name, 'unknown')            AS name,
			COALESCE(MAX(operator), '')              AS operator,
			COALESCE(MAX(category), '')              AS category,
			COUNT(*)                                 AS visits,
			COALESCE(MAX(contact), '')               AS contact,
			COALESCE(MAX(signature_agent), '')       AS signature_agent,
			MAX(created_at)                          AS last_seen,
			COUNT(*) FILTER (WHERE contact IS NOT NULL AND contact <> '') AS with_contact,
			COUNT(*) FILTER (WHERE bot_name IS NOT NULL
			                   AND bot_name NOT LIKE 'unknown%')          AS identified,
			COUNT(*) FILTER (WHERE verified)                              AS verified,
			COUNT(DISTINCT ip)                                            AS distinct_ips,
			COALESCE(
				(ARRAY_AGG(DISTINCT ptr) FILTER (WHERE ptr IS NOT NULL AND ptr <> ''))[1:5],
				ARRAY[]::TEXT[]
			)                                                             AS origins
		FROM bot_events
		WHERE site_id = $1 AND created_at >= $2 AND created_at < $3
		GROUP BY COALESCE(bot_name, 'unknown')
		ORDER BY visits DESC
		LIMIT $4
	`

	rows, err := h.pg.Pool().Query(r.Context(), q, p.site, p.from, p.to, limit)
	if err != nil {
		slog.Error("api: bots summary query failed", "err", err)
		http.Error(w, "query failed", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	resp := BotsSummaryResponse{Bots: []BotVisitor{}}
	for rows.Next() {
		var (
			b                     BotVisitor
			lastSeen              time.Time
			withContact, identSub uint64
		)
		if err := rows.Scan(&b.Name, &b.Operator, &b.Category, &b.Visits,
			&b.Contact, &b.SignatureAgent, &lastSeen, &withContact, &identSub,
			&b.Verified, &b.DistinctIPs, &b.Origins); err != nil {
			slog.Error("api: bots summary scan failed", "err", err)
			continue
		}
		if !lastSeen.IsZero() {
			b.LastSeen = lastSeen.UTC().Format(time.RFC3339)
		}
		resp.Total += b.Visits
		resp.WithContact += withContact
		resp.Identified += identSub
		resp.VerifiedTotal += b.Verified
		resp.Bots = append(resp.Bots, b)
	}
	writeJSON(w, resp)
}
