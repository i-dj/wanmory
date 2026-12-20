package report

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wanmory/wanmory/server/internal/version"
)

// center 是假的发布中心：记下收到的 hello 和 feedback
type center struct {
	mu    sync.Mutex
	hello []about
	got   []Feedback
	down  bool
}

func (c *center) serve(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.down {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		switch r.URL.Path {
		case "/v1/wanmory/hello":
			var a about
			_ = json.NewDecoder(r.Body).Decode(&a)
			c.hello = append(c.hello, a)
			_, _ = w.Write([]byte(`{"ok":true,"every":600}`))
		case "/v1/wanmory/feedback":
			var f Feedback
			_ = json.NewDecoder(r.Body).Decode(&f)
			c.got = append(c.got, f)
			w.WriteHeader(http.StatusCreated)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func release(t *testing.T, v string) {
	old := version.Version
	version.Version = v
	t.Cleanup(func() { version.Version = old })
}

func TestHide(t *testing.T) {
	for in, want := range map[string]string{
		"open /mnt/photos/张三/IMG_1.jpg: no such file": "open <path>: no such file",
		"GET /api/assets/:id: 数据库出错":                  "GET /api/assets/:id: 数据库出错",
		"https://x.test/a?token=abc&x=1":              "https://x.test/a?token=***&x=1",
		"postgres://wanmory:secret@db/wanmory failed": "postgres://db/wanmory failed",
		`exiftool "/data/uploads/a b.jpg" exited`:     `exiftool "<path> b.jpg" exited`,
	} {
		if got := hide(in); got != want {
			t.Errorf("hide(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAddSendsOnceAndKeepsWhenDown(t *testing.T) {
	release(t, "0.7.0")
	c := &center{down: true}
	srv := c.serve(t)
	file := filepath.Join(t.TempDir(), "reports.json")
	s := New(file, func(context.Context) string { return "dev-1" })
	s.server = srv.URL

	s.Add(Feedback{Kind: "error", Message: "GET /api/x: boom"})
	s.Add(Feedback{Kind: "error", Message: "GET /api/x: boom"}) // 同一个：只留一条
	s.Add(Feedback{Kind: "feedback", Message: "相册很好用", User: "jay"})
	if err := s.flush(context.Background()); err == nil {
		t.Fatal("发布中心连不上时应该返回错误")
	}

	// 重启：从磁盘上接着发
	c.mu.Lock()
	c.down = false
	c.mu.Unlock()
	again := New(file, func(context.Context) string { return "dev-1" })
	again.server = srv.URL
	again.load()
	if err := again.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(c.got) != 2 || c.got[0].Message != "GET /api/x: boom" || c.got[0].Device != "dev-1" || c.got[0].Build != 7000 || c.got[1].Kind != "feedback" {
		t.Fatalf("发到发布中心的不对：%+v", c.got)
	}
}

func TestDevBuildSendsNothing(t *testing.T) {
	release(t, "dev")
	s := New("", nil)
	s.Add(Feedback{Kind: "error", Message: "boom"})
	if len(s.list) != 0 {
		t.Fatal("本机开发的版本不该报")
	}
}

func TestRateLimit(t *testing.T) {
	s := New("", nil)
	now := time.Now()
	if !s.due("a", now) || s.due("a", now.Add(time.Minute)) || !s.due("a", now.Add(again+time.Second)) {
		t.Fatal("同一个问题 10 分钟只报一次")
	}
	for i := range perHour {
		s.due(strings.Repeat("x", i+1), now)
	}
	if s.due("new", now) {
		t.Fatal("一小时最多报 60 个")
	}
}

func TestWatch(t *testing.T) {
	release(t, "0.7.0")
	s := New("", nil)
	h := s.Watch(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/assets/0a1b2c3d-1111-2222-3333-444455556666/edit":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"数据库出错"}`))
		case "/api/ai":
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			_, _ = w.Write([]byte("ok"))
		}
	}))
	for _, p := range []string{"/api/assets/0a1b2c3d-1111-2222-3333-444455556666/edit", "/api/ai", "/api/ok"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, p, nil))
	}
	if len(s.list) != 1 || s.list[0].F.Message != "POST /api/assets/:id/edit: 数据库出错" || s.list[0].F.Status != 500 {
		t.Fatalf("只有 500 该报，编号换成 :id：%+v", s.list)
	}
}

func TestHello(t *testing.T) {
	release(t, "0.7.0")
	c := &center{}
	srv := c.serve(t)
	s := New("", func(context.Context) string { return "dev-1" })
	s.server = srv.URL
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		s.hello(ctx, time.Minute)
		close(done)
	}()
	for i := 0; i < 100; i++ {
		c.mu.Lock()
		n := len(c.hello)
		c.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	if len(c.hello) != 2 || c.hello[0].Event != "start" || c.hello[1].Event != "stop" || c.hello[0].Device != "dev-1" || c.hello[0].Build != 7000 {
		t.Fatalf("应该先报 start、退出时报 stop：%+v", c.hello)
	}
}
