// Package geo maps a client IP to an ISO 3166-1 alpha-2 country code using a
// country-level .mmdb file. DB-IP "IP to Country Lite" and MaxMind
// GeoLite2-Country share the format, so either file works without code changes.
//
// Only the country is read. City-level data on a small site is close to
// identifying a person, which a privacy-first tracker should not store.
package geo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/netip"
	"os"
	"sync/atomic"
	"time"

	"github.com/oschwald/maxminddb-golang/v2"
)

const checkInterval = 1 * time.Hour

type record struct {
	Country struct {
		ISOCode string `maxminddb:"iso_code"`
	} `maxminddb:"country"`
}

// Resolver looks up countries and hot-reloads the database file when its
// mtime changes. A missing or invalid file is not fatal: Country returns ""
// until a valid file appears, so the dashboard just shows no countries.
type Resolver struct {
	path   string
	reader atomic.Pointer[maxminddb.Reader]

	// Only touched by the goroutine running Run.
	mtime   time.Time
	missing bool
}

func New(path string) *Resolver {
	return &Resolver{path: path}
}

// Run loads the database, then re-checks it every hour. The first load runs
// here rather than in New because Verify walks the whole file, and startup
// should not wait on it.
func (r *Resolver) Run(ctx context.Context) {
	if r == nil || r.path == "" {
		return
	}
	r.reloadIfChanged()

	ticker := time.NewTicker(checkInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.reloadIfChanged()
		}
	}
}

// Country returns the country code for ip, or "" when unknown. Private,
// loopback and malformed addresses always return "".
func (r *Resolver) Country(ip string) string {
	if r == nil {
		return ""
	}
	db := r.reader.Load()
	if db == nil {
		return ""
	}
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ""
	}
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return ""
	}
	var rec record
	if err := db.Lookup(addr).Decode(&rec); err != nil {
		slog.Warn("geo: lookup failed", "err", err)
		return ""
	}
	if len(rec.Country.ISOCode) != 2 {
		return ""
	}
	return rec.Country.ISOCode
}

func (r *Resolver) reloadIfChanged() {
	info, err := os.Stat(r.path)
	if errors.Is(err, fs.ErrNotExist) {
		if !r.missing {
			slog.Warn("geo: database not found, country stays empty", "path", r.path)
			r.missing = true
		}
		return
	}
	if err != nil {
		slog.Error("geo: stat failed", "path", r.path, "err", err)
		return
	}
	r.missing = false
	if info.ModTime().Equal(r.mtime) {
		return
	}

	db, err := load(r.path)
	if err != nil {
		// Keep serving the previous reader; a bad download must not blank
		// the country column. Remember the mtime so we don't retry hourly.
		slog.Error("geo: load failed, keeping previous database", "path", r.path, "err", err)
		r.mtime = info.ModTime()
		return
	}
	r.reader.Store(db)
	r.mtime = info.ModTime()
	slog.Info("geo: database loaded",
		"type", db.Metadata.DatabaseType,
		"built", time.Unix(int64(db.Metadata.BuildEpoch), 0).UTC().Format(time.DateOnly))
}

// load reads the whole file into memory instead of memory-mapping it. A
// mapped reader must be Closed, and closing it while a request is mid-lookup
// reads unmapped memory. An in-memory reader is simply garbage-collected once
// the last lookup holding it returns.
func load(path string) (*maxminddb.Reader, error) {
	buf, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}
	db, err := maxminddb.OpenBytes(buf)
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	if err := db.Verify(); err != nil {
		return nil, fmt.Errorf("verify: %w", err)
	}
	return db, nil
}
