package report

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/wanmory/wanmory/server/internal/auth"
	"github.com/wanmory/wanmory/server/internal/httpx"
)

// Routes：
//
//	POST /api/feedback   网页上的问题（没接住的错误、找不到页面）和用户写的反馈，由服务器补上用户和编号再发
//	GET  /api/feedback   {"on": true}：这个版本会不会发（本机开发的版本不发，设置里就不显示「反馈问题」）
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/feedback", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, http.StatusOK, map[string]bool{"on": on()})
	})
	mux.HandleFunc("POST /api/feedback", s.receive)
}

func (s *Service) receive(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFrom(r.Context())
	if u == nil {
		httpx.Error(w, http.StatusUnauthorized, "请先登录")
		return
	}
	var f Feedback
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&f); err != nil {
		httpx.Error(w, http.StatusBadRequest, "反馈的格式不对")
		return
	}
	f.Message = strings.TrimSpace(f.Message)
	if f.Kind != "404" && f.Kind != "error" && f.Kind != written {
		httpx.Error(w, http.StatusBadRequest, "反馈的格式不对")
		return
	}
	if f.Message == "" {
		httpx.Error(w, http.StatusBadRequest, "写点什么再发送吧")
		return
	}
	if !on() {
		httpx.Error(w, http.StatusConflict, "开发版不发送反馈")
		return
	}
	s.Add(Feedback{Kind: f.Kind, Message: f.Message, Detail: f.Detail, URL: f.URL, Status: f.Status, User: u.Name, UserAgent: r.UserAgent()})
	httpx.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}
