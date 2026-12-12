package collect

import (
	"net/http/httptest"
	"testing"
)

func TestClientIP(t *testing.T) {
	cases := []struct {
		name       string
		realIP     string
		xff        string
		remoteAddr string
		want       string
	}{
		{
			name:   "X-Real-IP wins over a forged X-Forwarded-For",
			realIP: "81.2.3.4",
			xff:    "6.6.6.6, 81.2.3.4",
			want:   "81.2.3.4",
		},
		{
			name: "without X-Real-IP, rightmost X-Forwarded-For is the one nginx appended",
			xff:  "6.6.6.6, 81.2.3.4",
			want: "81.2.3.4",
		},
		{
			name: "trailing empty X-Forwarded-For entries are skipped",
			xff:  "81.2.3.4, ",
			want: "81.2.3.4",
		},
		{
			name:       "falls back to the socket address",
			remoteAddr: "81.2.3.4:51234",
			want:       "81.2.3.4",
		},
		{
			name:       "IPv6 socket address",
			remoteAddr: "[2a00:1450::1]:443",
			want:       "2a00:1450::1",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/collect", nil)
			req.RemoteAddr = c.remoteAddr
			if c.realIP != "" {
				req.Header.Set("X-Real-IP", c.realIP)
			}
			if c.xff != "" {
				req.Header.Set("X-Forwarded-For", c.xff)
			}
			if got := clientIP(req); got != c.want {
				t.Errorf("clientIP = %q, want %q", got, c.want)
			}
		})
	}
}
