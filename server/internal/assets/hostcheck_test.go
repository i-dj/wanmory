package assets

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseMountsAndMapping(t *testing.T) {
	m, err := ParseMounts("/mnt:/host/mnt")
	if err != nil || len(m) != 1 {
		t.Fatalf("parse: %v %v", m, err)
	}
	if p, ok := toContainer(m, "/mnt/pool1/个人/a"); !ok || p != "/host/mnt/pool1/个人/a" {
		t.Fatalf("map: %q %v", p, ok)
	}
	if _, ok := toContainer(m, "/mntx/evil"); ok {
		t.Fatal("/mntx must not match /mnt")
	}
	if _, ok := toContainer(m, "/etc"); ok {
		t.Fatal("/etc must not map")
	}
	if _, err := ParseMounts("mnt:/x"); err == nil {
		t.Fatal("relative host path accepted")
	}
}

func TestIsSkipped(t *testing.T) {
	skip := []string{"/host/mnt/pool1/个人"}
	if !isSkipped(skip, "/host/mnt/pool1/个人/bob") || !isSkipped(skip, "/host/mnt/pool1/个人") {
		t.Fatal("personal folder not skipped")
	}
	if isSkipped(skip, "/host/mnt/pool1/个人2") || isSkipped(skip, "/host/mnt/pool1/共享") {
		t.Fatal("over-skipping")
	}
}

func TestYesNASChecker(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Import-Token") != "tok" || r.Header.Get("X-On-Behalf-Of") != "bob" {
			w.WriteHeader(401)
			return
		}
		if r.URL.Path != "/api/v1/webapps/photos/sources/check" {
			w.WriteHeader(500)
			return
		}
		w.Write([]byte(`{"read":true,"write":false,"path":"/mnt/p","skip":["/mnt/p/x"]}`))
	}))
	defer srv.Close()
	a, err := NewYesNASChecker(srv.URL, "tok")(context.Background(), "bob", "/mnt/p")
	if err != nil || !a.Read || a.Write || len(a.Skip) != 1 {
		t.Fatalf("got %+v %v", a, err)
	}
	if _, err := NewYesNASChecker(srv.URL, "bad")(context.Background(), "bob", "/mnt/p"); err == nil {
		t.Fatal("401 not reported")
	}
	off := httptest.NewServer(http.NotFoundHandler())
	defer off.Close()
	if _, err := NewYesNASChecker(off.URL, "tok")(context.Background(), "bob", "/mnt/p"); !errors.Is(err, ErrHostOffline) {
		t.Fatalf("404 must be offline, got %v", err)
	}
}
