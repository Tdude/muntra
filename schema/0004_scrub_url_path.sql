-- 0004: redact credentials that sit in the URL path.
--
-- Before the collect-time filter (internal/collect/path.go), url_path and
-- referrer_path were stored raw, so a Fulla share link /fulla/view/<token>
-- kept its token in raw_events, in pageviews_hourly and on the dashboard.
-- This applies the same rule as redactPath: everything after the marker
-- becomes ':token'.
--
-- Keep the marker list in sync with secretPathMarkers in path.go.
--
-- Runs on every startup (migrate.Apply has no applied-files table). It is
-- idempotent: only paths that still differ from their redacted form match.

UPDATE raw_events
SET url_path = substring(url_path FROM '^(.*?/fulla/view/)') || ':token'
WHERE url_path LIKE '%/fulla/view/%'
  AND url_path NOT LIKE '%/fulla/view/:token';

UPDATE raw_events
SET referrer_path = substring(referrer_path FROM '^(.*?/fulla/view/)') || ':token'
WHERE referrer_path LIKE '%/fulla/view/%'
  AND referrer_path NOT LIKE '%/fulla/view/:token';

-- pageviews_hourly has url_path in its primary key, so the redacted rows are
-- merged into one row per (site, hour) before the originals are deleted.
-- Uniques are summed, which can overcount a visitor who opened two links in
-- the same hour; acceptable for a page nobody browses to.
WITH leaked AS (
    DELETE FROM pageviews_hourly
    WHERE url_path LIKE '%/fulla/view/%'
      AND url_path NOT LIKE '%/fulla/view/:token'
    RETURNING site_id, hour, url_path, views, uniques
)
INSERT INTO pageviews_hourly (site_id, hour, url_path, views, uniques)
SELECT site_id, hour,
       substring(url_path FROM '^(.*?/fulla/view/)') || ':token',
       SUM(views), SUM(uniques)
FROM leaked
GROUP BY site_id, hour, substring(url_path FROM '^(.*?/fulla/view/)')
ON CONFLICT (site_id, hour, url_path) DO UPDATE
SET views   = pageviews_hourly.views   + EXCLUDED.views,
    uniques = pageviews_hourly.uniques + EXCLUDED.uniques;
