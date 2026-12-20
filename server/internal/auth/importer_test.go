package auth

import (
	"net/http/httptest"
	"testing"
)

func TestImportUserTokenRules(t *testing.T) {
	s := &Service{}
	// 没设令牌：功能关着，带了令牌头也不认（走平常的登录）
	r := httptest.NewRequest("POST", "/api/uploads/", nil)
	r.Header.Set(importTokenHeader, "x")
	if u, claimed := s.importUser(r.Context(), r); u != nil || claimed {
		t.Fatalf("token unset: got %v %v", u, claimed)
	}

	s.SetImportToken("secret")
	// 没带令牌头：走平常的登录
	r = httptest.NewRequest("POST", "/api/uploads/", nil)
	if u, claimed := s.importUser(r.Context(), r); u != nil || claimed {
		t.Fatalf("no header: got %v %v", u, claimed)
	}
	// 令牌不对：直接拒绝（claimed 为真、没有人）
	r = httptest.NewRequest("POST", "/api/uploads/", nil)
	r.Header.Set(importTokenHeader, "wrong")
	r.Header.Set(importUserHeader, "someone")
	if u, claimed := s.importUser(r.Context(), r); u != nil || !claimed {
		t.Fatalf("wrong token: got %v %v", u, claimed)
	}
	// 别的接口不认这个令牌，哪怕令牌是对的
	r = httptest.NewRequest("GET", "/api/assets", nil)
	r.Header.Set(importTokenHeader, "secret")
	r.Header.Set(importUserHeader, "someone")
	if u, claimed := s.importUser(r.Context(), r); u != nil || claimed {
		t.Fatalf("other path: got %v %v", u, claimed)
	}
	// 令牌对但没说替谁传：拒绝
	r = httptest.NewRequest("POST", "/api/uploads/", nil)
	r.Header.Set(importTokenHeader, "secret")
	if u, claimed := s.importUser(r.Context(), r); u != nil || !claimed {
		t.Fatalf("no user: got %v %v", u, claimed)
	}
}

func TestImportAllowed(t *testing.T) {
	for path, want := range map[string]bool{
		"/api/uploads/abc": true, "/api/sources": true, "/api/sources/1/scan": true, "/api/settings/x": true,
		"/api/ai/status": true, "/api/perf": true, "/api/users": false, "/api/assets": false, "/api/auth/logout": false,
	} {
		if importAllowed(path) != want {
			t.Errorf("importAllowed(%q) = %v, want %v", path, !want, want)
		}
	}
}
