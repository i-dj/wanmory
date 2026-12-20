package report

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"regexp"
	"strconv"

	"github.com/wanmory/wanmory/server/internal/auth"
)

// 接口地址里的编号换成 :id，同一个接口出的同一个错只算一个
var ids = regexp.MustCompile(`/(?:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|\d+)(/|$)`)

// Watch 包在接口外面：回答 5xx 的报上去。503 是「还没准备好」（例如 AI 服务在加载），不算
func (s *Service) Watch(next http.Handler) http.Handler {
	if !on() {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &recorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		if rec.status < 500 || rec.status == http.StatusServiceUnavailable {
			return
		}
		reason := "HTTP " + strconv.Itoa(rec.status)
		var body struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(rec.body.Bytes(), &body) == nil && body.Error != "" {
			reason = body.Error
		}
		f := Feedback{Kind: "error", Message: r.Method + " " + ids.ReplaceAllString(r.URL.Path, "/:id$1") + ": " + reason,
			URL: r.URL.Path, Status: rec.status, UserAgent: r.UserAgent()}
		if u := auth.UserFrom(r.Context()); u != nil {
			f.User = u.Name
		}
		s.Add(f)
	})
}

// recorder 记下状态码；出错时留下回答的开头（错误提示）
type recorder struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (r *recorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	if r.status >= 500 && r.body.Len() < 2048 {
		r.body.Write(b[:min(len(b), 2048-r.body.Len())])
	}
	return r.ResponseWriter.Write(b)
}

func (r *recorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap 让 http.ResponseController 找得到原来的 ResponseWriter（长连接、超时设置）
func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// Hijack 给 WebSocket 之类要接管连接的用
func (r *recorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := r.ResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, http.ErrNotSupported
}
