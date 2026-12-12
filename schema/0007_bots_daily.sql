-- 0007: permanent daily bot aggregates.
--
-- bot_events is deliberately short-lived: addresses are scrubbed after a month
-- and rows deleted after six (see 0006 and internal/retention). That is right
-- for raw rows and wrong for history, because comparing this October with last
-- October needs numbers that outlive them.
--
-- So the counts are rolled up here daily, and this table is NEVER touched by
-- retention. It holds no addresses and no user agents: only how many visits a
-- bot family made, how many of those were verified, and how many distinct
-- addresses it used. A count of addresses is not an address.
--
-- Keyed per bot family per day rather than per URL: "which crawlers, how
-- often, and were they real" is the question that survives into next year,
-- whereas which exact page was crawled in March is not.
--
-- Idempotent; the migration runner re-applies every file on every boot.

CREATE TABLE IF NOT EXISTS bots_daily (
    site_id         TEXT    NOT NULL,
    day             DATE    NOT NULL,
    bot_name        TEXT    NOT NULL,
    -- Attributes, not key parts: a family's operator and category do not
    -- change day to day, and keying on them would split one bot into several
    -- rows the first time a signature was refined.
    operator        TEXT    NOT NULL DEFAULT '',
    category        TEXT    NOT NULL DEFAULT '',
    visits          INTEGER NOT NULL DEFAULT 0,
    -- Of those visits, how many were proven by forward-confirmed reverse DNS.
    -- Kept separately so the "how much of this is provable" ratio survives too.
    verified_visits INTEGER NOT NULL DEFAULT 0,
    -- How many distinct addresses the family used that day. A number, never
    -- the addresses themselves, so this stays safe to keep forever.
    distinct_ips    INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (site_id, day, bot_name)
);

CREATE INDEX IF NOT EXISTS idx_bots_daily_site_day ON bots_daily (site_id, day DESC);
