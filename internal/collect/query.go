package collect

import "net/url"

// allowedQueryKeys are the only URL query parameters Muntra stores. Anything
// else is dropped at collect time: in practice the rest were click IDs
// (fbclid, ved), one-time tokens from emailed links, and once even password
// fields from a form that submitted as GET. None of that belongs in analytics.
//
// Keep in sync with schema/0003_scrub_url_query.sql, which applies the same
// list to rows stored before this filter existed.
var allowedQueryKeys = map[string]bool{
	"utm_source":   true,
	"utm_medium":   true,
	"utm_campaign": true,
	"utm_term":     true,
	"utm_content":  true,
	"ref":          true,
	"tag":          true,
}

const maxQueryValueLen = 100

// filterQuery keeps only allowed parameters, each value capped in length.
// An unparseable query is dropped entirely rather than stored raw.
func filterQuery(raw string) string {
	if raw == "" {
		return ""
	}
	parsed, err := url.ParseQuery(raw)
	if err != nil {
		return ""
	}
	kept := url.Values{}
	for key, values := range parsed {
		if !allowedQueryKeys[key] {
			continue
		}
		for _, v := range values {
			kept.Add(key, truncate(v, maxQueryValueLen))
		}
	}
	return kept.Encode()
}
