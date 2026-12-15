package httpx

import (
	"net/http/httptest"
	"testing"
)

func TestPrefix(t *testing.T) {
	for in, want := range map[string]string{
		"":                "",
		"/apps/photos":    "/apps/photos",
		"/apps/photos/":   "/apps/photos",
		"apps/photos":     "",
		"/apps/../x":      "",
		"/apps/./x":       "",
		"/a\"><script>":   "",
		"/apps/photos?x":  "",
		"//evil.example":  "",
		"/apps/photo-s_1": "/apps/photo-s_1",
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("X-Forwarded-Prefix", in)
		if got := Prefix(r); got != want {
			t.Errorf("Prefix(%q) = %q, want %q", in, got, want)
		}
	}
}
