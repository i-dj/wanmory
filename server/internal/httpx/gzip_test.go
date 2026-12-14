package httpx

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func serve(h http.HandlerFunc, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", path, nil)
	r.Header.Set("Accept-Encoding", "gzip, br")
	Gzip(h).ServeHTTP(w, r)
	return w
}

func TestGzipCompressesLargeJSON(t *testing.T) {
	body := "[" + strings.Repeat(`{"id":"abc","lat":1.23},`, 500) + "{}]"
	w := serve(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, body[:100])
		io.WriteString(w, body[100:])
	}, "/api/assets")
	if w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("not compressed: %v", w.Header())
	}
	zr, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(zr)
	if string(got) != body {
		t.Errorf("body changed after compression")
	}
}

func TestGzipLeavesOthersAlone(t *testing.T) {
	small := serve(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, `{"ok":true}`)
	}, "/api/x")
	if small.Header().Get("Content-Encoding") != "" || small.Body.String() != `{"ok":true}` || small.Code != 201 {
		t.Errorf("small JSON: %d %v %q", small.Code, small.Header(), small.Body.String())
	}
	img := serve(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(make([]byte, 5000))
	}, "/api/assets/1/original")
	if img.Header().Get("Content-Encoding") != "" || img.Body.Len() != 5000 {
		t.Errorf("image was compressed")
	}
	empty := serve(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }, "/api/x")
	if empty.Code != http.StatusNoContent || empty.Header().Get("Content-Encoding") != "" {
		t.Errorf("204: %d %v", empty.Code, empty.Header())
	}
}
