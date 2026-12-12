# Muntra

![Muntra: analytics without the surveillance circus](docs/img/muntra-banner.jpg)

The sales-pitch: This tracker on your site is ~1 KB gzipped, async, no dependencies! 
Lightweight, GDPR-friendly web analytics. Nothing "phoning home". 
**Single Go binary, ~15 MB image, ~50 MB RSS regardless of traffic.** 
Built as a drop-in, set-and-forget replacement for Umami without the Next.js + Prisma memory creep.

[![License: AGPL v3](https://img.shields.io/badge/License-AGPL_v3-blue.svg)](https://www.gnu.org/licenses/agpl-3.0)

[Read about it and all my mistakes here](https://idunworks.com/blog/building-muntra).

## Why

Umami is arguably a great product but it's a Next.js app that drifts to 1 GB RAM over a few days. Most people solve it by restarting it. That is an architectural decision I can't live with. If you have a small VPS hosting a handful of sites, that's most of your memory budget for analytics that should be a rounding error. I have enough challenges with my own memory. Don't need the same on my servers!

Muntra is:

- **One static Go binary**, distroless image, ~15 MB total.
- **Bounded memory**: Redis as buffer (128 MB hard cap), Postgres as durable store. The only in-process cache (reverse DNS answers for bots) is capped at 10,000 entries.
- **GDPR-clean by design for people**: the visitor identifier is `sha256(ip + ua + daily_salt)`. The salt is regenerated each UTC midnight, kept in Redis with a 25-hour TTL, then deleted. After deletion, no party (including you) can correlate hashes across days. A human's IP address is never stored. Query strings and share-link tokens are scrubbed from URLs before storage. Bots are the one exception, see [Bots and AI agents](#bots-and-ai-agents).
- **Bots counted, kept apart**: crawlers and AI agents that announce themselves are identified, classified and counted in their own tables, so they never inflate the human numbers. Where the operator supports it, the claim is verified by reverse DNS.
- **Country lookup built in**: reads a country-level `.mmdb` file (DB-IP Lite or MaxMind GeoLite2-Country). Country only, never city.
- **Origin validation** — per-site Origin/Referer allowlist on `/collect` stops anyone from spoofing events.
- **Schema migrations auto-apply** on container startup. Adding columns to `raw_events` is a `.sql` file in `schema/`, idempotent (`ADD COLUMN IF NOT EXISTS`).
- **First-party serveable** — front Muntra under `your-domain.com/muntra/` via nginx and ad-blockers stop blocking it.

What it tracks: pageviews, unique visitors, sessions, top URLs, referrers, browsers (with versions), OS (with versions), device class, country (with a `.mmdb` file mounted, see [Country lookup](#country-lookup)), viewport, timezone, screen, pixel ratio, custom events. Daily rollups maintained automatically.

## Quickstart

```sh
git clone https://github.com/Tdude/muntra.git
cd muntra
cp .env.example .env
$EDITOR .env                          # set MUNTRA_DB_PASSWORD + MUNTRA_DASHBOARD_TOKEN
docker compose up -d
curl http://127.0.0.1:8090/health      # {"status":"ok"}
```

That's it — the migrations run on first start, the salt rotates itself, the flush worker writes batches to Postgres every 60s.

## Integrate the tracker

Drop one `<script>` tag into your page (any framework, any backend). The tracker is ~2 KB as served, ~1 KB gzipped, async, no dependencies.

```html
<script async
        src="https://your-domain.com/muntra/script.js"
        data-site-id="mysite"></script>
```

The site ID must be in `MUNTRA_ALLOWED_SITES`. The script auto-detects the `/collect` endpoint from its own URL — so `https://your-domain.com/muntra/script.js` will POST to `https://your-domain.com/muntra/collect`. No CORS issues if served first-party.

For SPA navigation (Svelte / React / Vue / Next.js), the tracker patches `history.pushState`/`replaceState` and re-fires a pageview on each route change. Nothing to wire up.

To track custom events:

```js
window.muntra.track('signup', { plan: 'pro' });
```

## Configuration

| Env var                  | Default                     | Purpose                                                                 |
| ------------------------ | --------------------------- | ----------------------------------------------------------------------- |
| `MUNTRA_HTTP_ADDR`        | `:8090`                     | Listen address                                                          |
| `MUNTRA_REDIS_URL`        | `redis://localhost:6379/0`  | Event buffer + salt store                                               |
| `MUNTRA_POSTGRES_DSN`     | _required_                  | Durable store                                                           |
| `MUNTRA_ALLOWED_SITES`    | _required_                  | Comma-separated site IDs accepted by `/collect`                         |
| `MUNTRA_SITE_ORIGINS`     | _empty_                     | Per-site Origin allowlist. `site:host1,host2\|site:host3` (see below)   |
| `MUNTRA_DASHBOARD_TOKEN`  | _required_                  | Bearer secret for `/api/*` dashboard queries                            |
| `MUNTRA_FLUSH_INTERVAL`   | `60s`                       | How often the flush worker drains Redis → Postgres                      |
| `MUNTRA_FLUSH_BATCH_SIZE` | `500`                       | Max events per `COPY` batch                                             |
| `MUNTRA_ROLLUP_INTERVAL`  | `15m`                       | How often pre-aggregated tables get refreshed                           |
| `MUNTRA_INGEST_TOKEN`     | _= dashboard token_         | Bearer secret for `POST /collect/bot`. Set it to separate the write token from the read-only dashboard token |
| `MUNTRA_GEOIP_DB`         | `/geo/country.mmdb`         | Country-level `.mmdb` file. Missing file = country stays empty, nothing fails |
| `MUNTRA_RETENTION_INTERVAL` | `6h`                      | How often the retention worker runs                                     |
| `MUNTRA_BOT_IP_RETENTION_DAYS` | `30`                   | Days before a bot's IP address is erased (the row stays)                |
| `MUNTRA_BOT_RETENTION_DAYS` | `180`                     | Days before a bot row is deleted                                        |
| `MUNTRA_BOT_RETENTION_MAX_DAYS` | `365`                 | Roof both values above are clamped to. `0` here, and only here, allows keeping forever |

### Site Origins (anti-spoof, recommended)

By default `/collect` accepts any Origin if the `site_id` is allowed. Real production sites should constrain this. Example:

```sh
MUNTRA_SITE_ORIGINS=mysite:example.com,www.example.com|blog:blog.example.com
```

Now `/collect` POSTs with `site_id=mysite` only succeed if the request's Origin (or Referer fallback) host is `example.com` or `www.example.com`. Anything else → `403`.

## Endpoints

Public (CORS-friendly, no auth — meant for browser):

- `POST /collect`: ingest one event. Tracker JS posts here.
- `GET  /script.js`: serves the embedded tracker.
- `GET  /health`: `{"status":"ok"}`.

Server-to-server (require `Authorization: Bearer $MUNTRA_INGEST_TOKEN`):

- `POST /collect/bot`: your web server reports a crawler's page request (see [Bots and AI agents](#bots-and-ai-agents)).

Dashboard API (require `Authorization: Bearer $MUNTRA_DASHBOARD_TOKEN`):

- `GET /api/stats?site=X&from=ms&to=ms`: totals + previous-period deltas (pageviews, visitors, visits).
- `GET /api/timeseries?site=X&from=ms&to=ms&unit=hour|day|month`: bucketed points.
- `GET /api/breakdown?site=X&by=url|referrer|country|browser|os|device&limit=N`: top-N grouping.
- `GET /api/live?site=X`: active visitors in the last 5 min.
- `GET /api/bots/summary?site=X&from=ms&to=ms`: bot visits per bot, with operator, category and verification.
- `GET /api/bots/breakdown?site=X&from=ms&to=ms&by=url|name|operator|category|country|source|ip|ptr|verified_operator&limit=N`: top-N bot grouping.
- `GET /api/bots/history?site=X&from=ms&to=ms&unit=day|month[&name=bot]`: long-range bot counts from the permanent daily table, unaffected by retention.

Time ranges are unix milliseconds. Browse the response shapes in `internal/api/handler.go` and `internal/api/bots.go`.

## Bots and AI agents

Bots are counted, not thrown away, and never mixed into the human numbers. They live in their own tables (`bot_events`, `bots_daily`), so every pageview, visitor and referrer figure stays human-only.

**Two ways in.** Most crawlers (GPTBot, ClaudeBot, CCBot and friends) fetch HTML and never run JavaScript, so they never reach `/collect`. Your web server reports them instead, with one fire-and-forget `POST /collect/bot` per crawler request:

```json
{ "site_id": "mysite", "url": "https://example.com/blog/post", "user_agent": "<the bot's UA>", "ip": "<the bot's IP>" }
```

The few bots that do run the tracker are caught at `/collect` and land in the same bot table.

**Classified.** About 60 signatures sort known agents into AI crawler, AI agent (fetching for a person right now), search, SEO tool, social/link preview, and other, each with its operator (OpenAI, Anthropic, Google, ...).

**Verified where possible.** A User-Agent is a claim anyone can forge. For operators that document it (Google, Microsoft, Apple and others), Muntra checks the claim with forward-confirmed reverse DNS: the IP's PTR name must belong to the operator *and* resolve back to the same IP. A forged Googlebot from a random address stays unverified. The big AI crawlers publish IP ranges instead of PTR names, so a missing ✓ for them is normal, not an accusation. DNS runs in the flush worker, cached and with a 2 s timeout, never on the request path.

**The limit, stated plainly.** Only bots that say what they are are counted. A scraper that sends a normal browser User-Agent looks exactly like a person and is counted as one. Treat the bot numbers as a floor.

**The privacy exception.** Bot IP addresses *are* stored raw, because a forgery can't be checked without the address. Bots are automated clients, not people, and human IPs are still never stored. The exception has a clock on it: after `MUNTRA_BOT_IP_RETENTION_DAYS` (30) the address is erased, after `MUNTRA_BOT_RETENTION_DAYS` (180) the row is deleted. `bots_daily` keeps per-bot daily counts with no addresses or user agents, permanently, so long-range history survives the deletion.

## Country lookup

Mount a country-level `.mmdb` file at `MUNTRA_GEOIP_DB` (default `/geo/country.mmdb`). [DB-IP IP to Country Lite](https://db-ip.com/db/download/ip-to-country-lite) (free, CC BY 4.0, credit required on any page that shows the data) and MaxMind GeoLite2-Country share the format, so either works. The file is re-read when it changes, so a monthly update needs no restart. Only the country is read: city-level data on a small site comes close to identifying a person.

## Front Muntra behind nginx (first-party)

See [`docs/nginx.example.conf`](docs/nginx.example.conf) for a complete vhost. Key block:

```nginx
location /muntra/ {
    proxy_pass http://127.0.0.1:8090/;
    proxy_set_header Host              $host;
    proxy_set_header X-Real-IP         $remote_addr;
    proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
}
```

The trailing slash on `proxy_pass` strips the `/muntra/` prefix so the container sees `/script.js`, `/collect`, `/api/*`.

Serving first-party means ad-blockers don't recognize the path as a tracker — events from real users actually arrive.

## Schema

Human visits live in one durable table, `raw_events`, plus a rollup table per analytic dimension (`schema/0001_init.sql`). Bots live apart, in `bot_events` (retention-pruned) and `bots_daily` (permanent counts) (`schema/0005`–`0007`). `0003` and `0004` scrub query strings and share-link tokens out of stored URLs.

The migration runner (`internal/migrate`) walks `schema/*.sql` in lexical order on startup and runs each via `pgx.Exec`. Every file must be idempotent (`CREATE TABLE IF NOT EXISTS`, `ADD COLUMN IF NOT EXISTS`). No version-tracking table — we just re-run everything every boot. Cheap, removes "did the migration apply?" footguns.

Adding fields = drop a new SQL file in `schema/`, restart the container.

## What it doesn't do (yet)

- Count bots that pretend to be browsers. See [the limit](#bots-and-ai-agents).
- Multi-region deployments: single Redis + single Postgres.
- A web admin. Muntra is the *ingestion + API* layer; bring your own dashboard. The `/api/*` endpoints are stable. The [demo](https://idunworks.com/muntra-demo) shows the dashboard I built for my own CMS on top of them, filled with made-up data.
- E-commerce conversion tracking: events are pageviews + arbitrary custom events; you compose funnels client-side.

## License

[AGPL-3.0-or-later](LICENSE). If you run a modified version as a network service, you must publish the modifications under the same license. The unmodified version can be self-hosted freely.
