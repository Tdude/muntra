package collect

import "strings"

// secretPathMarkers are path segments followed by a credential. Everything
// after the marker is replaced with redactedSegment before storage, so a
// share link like /fulla/view/<token> is counted as one page and the token
// never reaches raw_events, pageviews_hourly or the dashboard.
//
// Keep in sync with schema/0004_scrub_url_path.sql, which applies the same
// rule to rows stored before this filter existed.
var secretPathMarkers = []string{
	"/fulla/view/",
}

const redactedSegment = ":token"

// redactPath replaces whatever follows a secret marker with ":token".
func redactPath(p string) string {
	for _, marker := range secretPathMarkers {
		if i := strings.Index(p, marker); i >= 0 {
			return p[:i+len(marker)] + redactedSegment
		}
	}
	return p
}
