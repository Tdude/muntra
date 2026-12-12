package geo

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/maxmind/mmdbwriter"
	"github.com/maxmind/mmdbwriter/mmdbtype"
)

// writeDB builds a tiny country database mapping each CIDR to a country code.
func writeDB(t *testing.T, path string, networks map[string]string) {
	t.Helper()
	tree, err := mmdbwriter.New(mmdbwriter.Options{
		DatabaseType: "Test-Country",
		Description:  map[string]string{"en": "muntra geo test fixture"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for cidr, code := range networks {
		_, network, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatal(err)
		}
		value := mmdbtype.Map{
			"country": mmdbtype.Map{"iso_code": mmdbtype.String(code)},
		}
		if err := tree.Insert(network, value); err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := tree.WriteTo(f); err != nil {
		t.Fatal(err)
	}
}

func loaded(t *testing.T, networks map[string]string) (*Resolver, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "country.mmdb")
	writeDB(t, path, networks)
	r := New(path)
	r.reloadIfChanged()
	return r, path
}

func TestCountry(t *testing.T) {
	r, _ := loaded(t, map[string]string{
		"81.0.0.0/8":     "SE",
		"2a00:1450::/32": "DE",
	})

	cases := []struct {
		ip   string
		want string
	}{
		{"81.2.3.4", "SE"},
		{"::ffff:81.2.3.4", "SE"}, // IPv4-mapped IPv6
		{"2a00:1450::1", "DE"},
		{"8.8.8.8", ""},      // not in the database
		{"192.168.1.10", ""}, // private
		{"127.0.0.1", ""},    // loopback
		{"not-an-ip", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := r.Country(c.ip); got != c.want {
			t.Errorf("Country(%q) = %q, want %q", c.ip, got, c.want)
		}
	}
}

// TestRealDatabase runs only when MUNTRA_GEOIP_TEST_DB points at a downloaded
// DB-IP or GeoLite2 file. It proves the real file passes Verify, which is
// stricter than the format spec, so a vendor quirk can't silently disable geo.
func TestRealDatabase(t *testing.T) {
	path := os.Getenv("MUNTRA_GEOIP_TEST_DB")
	if path == "" {
		t.Skip("set MUNTRA_GEOIP_TEST_DB to a real country .mmdb")
	}
	start := time.Now()
	r := New(path)
	r.reloadIfChanged()
	t.Logf("load + verify took %s", time.Since(start))

	cases := map[string]string{
		"8.8.8.8":  "US",
		"10.0.0.1": "",
	}
	for ip, want := range cases {
		if got := r.Country(ip); got != want {
			t.Errorf("Country(%q) = %q, want %q", ip, got, want)
		}
	}
	// IPv6 must resolve to some country. Anycast ranges like Google's DNS
	// have no single true answer, and vendors disagree on them.
	if got := r.Country("2001:4860:4860::8888"); len(got) != 2 {
		t.Errorf("IPv6 lookup = %q, want a two-letter code", got)
	}
}

func BenchmarkCountry(b *testing.B) {
	path := os.Getenv("MUNTRA_GEOIP_TEST_DB")
	if path == "" {
		b.Skip("set MUNTRA_GEOIP_TEST_DB to a real country .mmdb")
	}
	r := New(path)
	r.reloadIfChanged()
	b.ReportAllocs()
	for b.Loop() {
		r.Country("81.2.3.4")
	}
}

func TestMissingFileIsNotFatal(t *testing.T) {
	r := New(filepath.Join(t.TempDir(), "absent.mmdb"))
	r.reloadIfChanged()
	if got := r.Country("81.2.3.4"); got != "" {
		t.Errorf("Country with no database = %q, want empty", got)
	}
}

func TestNilResolver(t *testing.T) {
	var r *Resolver
	if got := r.Country("81.2.3.4"); got != "" {
		t.Errorf("nil resolver = %q, want empty", got)
	}
	r.Run(context.Background()) // must return immediately, not panic
}

func TestReloadOnChange(t *testing.T) {
	r, path := loaded(t, map[string]string{"81.0.0.0/8": "SE"})

	// Replace the file the way the update script does: write a new file,
	// then rename it over the old one.
	next := path + ".new"
	writeDB(t, next, map[string]string{"81.0.0.0/8": "NO"})
	future := time.Now().Add(time.Minute)
	if err := os.Chtimes(next, future, future); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(next, path); err != nil {
		t.Fatal(err)
	}

	r.reloadIfChanged()
	if got := r.Country("81.2.3.4"); got != "NO" {
		t.Errorf("after reload = %q, want NO", got)
	}
}

func TestCorruptUpdateKeepsPreviousDatabase(t *testing.T) {
	r, path := loaded(t, map[string]string{"81.0.0.0/8": "SE"})

	if err := os.WriteFile(path, []byte("not a database"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Minute)
	if err := os.Chtimes(path, future, future); err != nil {
		t.Fatal(err)
	}

	r.reloadIfChanged()
	if got := r.Country("81.2.3.4"); got != "SE" {
		t.Errorf("after corrupt update = %q, want previous answer SE", got)
	}
}
