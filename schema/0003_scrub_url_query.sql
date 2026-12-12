-- 0003: drop query parameters Muntra should never have stored.
--
-- Before the collect-time filter (internal/collect/query.go), raw_events kept
-- the whole query string: click IDs, one-time tokens from emailed links, and
-- password fields from a reset form that submitted as GET. This rewrites every
-- stored query to the same allowlist the collector now applies.
--
-- Keep the key list in sync with allowedQueryKeys in query.go.
--
-- Runs on every startup (migrate.Apply has no applied-files table). It is
-- idempotent and cheap after the first run: only rows whose filtered query
-- differs from the stored one are updated.

WITH filtered AS (
    SELECT
        e.id,
        NULLIF(
            string_agg(t.kv, '&' ORDER BY t.ord) FILTER (
                WHERE split_part(t.kv, '=', 1) IN (
                    'utm_source', 'utm_medium', 'utm_campaign', 'utm_term',
                    'utm_content', 'ref', 'tag'
                )
            ),
            ''
        ) AS q
    FROM raw_events e
    CROSS JOIN LATERAL unnest(string_to_array(e.url_query, '&'))
        WITH ORDINALITY AS t(kv, ord)
    WHERE e.url_query IS NOT NULL AND e.url_query <> ''
    GROUP BY e.id
)
UPDATE raw_events r
SET url_query = f.q
FROM filtered f
WHERE r.id = f.id
  AND r.url_query IS DISTINCT FROM f.q;
