-- 0005: bot and agent visits, in their own table.
--
-- Deliberately NOT a flag on raw_events. Every existing rollup, breakdown and
-- dashboard number reads raw_events without a bot predicate, so adding bot rows
-- there would silently shift every historical metric unless each query
-- remembered to exclude them. A separate table cannot corrupt numbers that are
-- already trusted, and it can be dropped wholesale if the experiment fails.
--
-- No visitor_hash and no IP. A crawler is not a person, so there is nothing to
-- pseudonymise, and Muntra's standing rule is that a raw IP never lands in
-- Postgres. `operator` carries the useful part (who runs this bot) and is
-- derived at ingest from the User-Agent.
--
-- `contact` is the one field that can hold personal data: it is whatever a
-- client put in the RFC 9110 `From:` header, which is specified as the email
-- address of the human responsible for the requesting agent. Almost nothing
-- sets it. Treat it as personal data if it ever fills up.
--
-- Idempotent, like every migration here: the runner re-applies all of them on
-- every boot (see internal/migrate).

CREATE TABLE IF NOT EXISTS bot_events (
    id              BIGSERIAL   PRIMARY KEY,
    site_id         TEXT        NOT NULL,
    url_path        TEXT        NOT NULL,
    -- Normalised lowercase family, e.g. 'gptbot', 'claudebot', 'googlebot'.
    bot_name        TEXT,
    -- Who runs it, e.g. 'OpenAI', 'Anthropic', 'Google'. '' when unrecognised.
    operator        TEXT,
    -- Broad class: 'ai_crawler' | 'ai_agent' | 'search' | 'seo' | 'social' | 'other'.
    category        TEXT,
    user_agent      TEXT,
    country         TEXT,
    -- RFC 9110 From: header, when the client sets one.
    contact         TEXT,
    -- Web Bot Auth: the Signature-Agent header, when the client signs requests.
    signature_agent TEXT,
    -- How we learned about it: 'server' (SvelteKit hook saw the HTML request)
    -- or 'beacon' (the bot executed the tracker JS and hit /collect).
    source          TEXT        NOT NULL DEFAULT 'server',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_bot_events_site_time ON bot_events (site_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_bot_events_name      ON bot_events (site_id, bot_name);
CREATE INDEX IF NOT EXISTS idx_bot_events_path      ON bot_events (site_id, url_path);
