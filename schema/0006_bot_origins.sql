-- 0006: where a bot actually came from.
--
-- Adds the origin of a bot visit so a claimed identity can be checked against
-- a provable one. The User-Agent is self-reported and trivially forged; the
-- address a packet arrived from is not.
--
-- POLICY NOTE. Muntra stores no raw IP for human visitors: they are hashed
-- with a daily-rotating salt (see internal/salt) specifically so they cannot
-- be correlated across days. bot_events is the deliberate exception, decided
-- by the site owner on 2026-10-24: these rows are automated clients, the owner
-- is the sole server administrator, and distinguishing a real crawler from a
-- forgery is not possible without the address. The exception is scoped to this
-- table and must not be used as precedent for raw_events.
--
-- The occasional false positive (a human misread as a bot by the User-Agent
-- pre-filter) is the reason `verified` exists: it narrows what counts as a
-- known crawler rather than widening what gets stored.
--
-- Idempotent; the migration runner re-applies every file on every boot.

ALTER TABLE bot_events ADD COLUMN IF NOT EXISTS ip TEXT;

-- Reverse DNS (PTR) for `ip`. Valuable even when it proves nothing about the
-- operator: 'ec2-…compute-1.amazonaws.com' still says which network the visit
-- came from, which is the practical meaning of "where is this bot from".
ALTER TABLE bot_events ADD COLUMN IF NOT EXISTS ptr TEXT;

-- TRUE only when forward-confirmed reverse DNS passed AND the PTR name belongs
-- to the operator the User-Agent claimed. This is the real test: PTR -> name,
-- name -> addresses, one of which must be the original IP. A forged Googlebot
-- from a rented VPS fails it.
ALTER TABLE bot_events ADD COLUMN IF NOT EXISTS verified BOOLEAN NOT NULL DEFAULT FALSE;

-- The operator proven by the PTR name, which may differ from the one claimed
-- in the User-Agent. A mismatch is the interesting case: something is lying.
ALTER TABLE bot_events ADD COLUMN IF NOT EXISTS verified_operator TEXT;

CREATE INDEX IF NOT EXISTS idx_bot_events_ip       ON bot_events (site_id, ip);
CREATE INDEX IF NOT EXISTS idx_bot_events_verified ON bot_events (site_id, verified);
