package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCrossSite(t *testing.T) {
	cases := []struct {
		method, site, origin string
		want                 bool
	}{
		{"GET", "cross-site", "", false}, // 读的请求不管
		{"POST", "same-origin", "", false},
		{"POST", "none", "", false},
		{"POST", "cross-site", "", true},
		{"POST", "same-site", "", true}, // 同一台机器别的端口、别的子域名
		{"DELETE", "", "https://evil.example", true},
		{"PUT", "", "http://photos.local:8080", false},
		{"POST", "", "null", true},
		{"POST", "", "", false}, // 手机 App、命令行
	}
	for _, c := range cases {
		r := httptest.NewRequest(c.method, "http://photos.local:8080/api/users", nil)
		if c.site != "" {
			r.Header.Set("Sec-Fetch-Site", c.site)
		}
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if got := crossSite(r); got != c.want {
			t.Errorf("%s site=%q origin=%q: got %v, want %v", c.method, c.site, c.origin, got, c.want)
		}
	}
	h := SecureHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "http://photos.local/api/users", nil)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("cross-site POST: got %d, want 403", w.Code)
	}
}
