// Package report 往发布中心（up.yuzbit.com）报两样东西：
//
//   - 启动和在线（hello）：启动时 start，运行中每隔一会儿 beat，退出时 stop。发布中心靠它统计今天启动了几台、现在几台在线
//   - 问题（feedback）：服务器出错（5xx）、后台任务失败、网页上没接住的错误，还有用户在设置里写的反馈
//
// 都带上这台相册的随机编号（见 cmd/wanmory/update.go），不带照片、文件名和密码：路径换成 <path>，网址里的令牌换成 ***。
// 同一个问题 10 分钟只报一次，一小时最多 60 个；连不上发布中心时存在磁盘上，连上了再一起发。本机开发（版本 dev）什么都不发
package report

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wanmory/wanmory/server/internal/version"
)

const (
	server = "https://up.yuzbit.com"
	app    = "wanmory" // 在发布中心里的 ID

	again      = 10 * time.Minute // 同一个问题这段时间里只报一次
	perHour    = 60
	maxWaiting = 200 // 连不上时最多存这么多条
	written    = "feedback"
)

// Feedback 是报给发布中心的一个问题，字段和发布中心的 /v1/<app>/feedback 一样
type Feedback struct {
	Kind      string `json:"kind"` // "404"、"error"，用户写的是 "feedback"
	Message   string `json:"message"`
	Detail    string `json:"detail,omitempty"`
	URL       string `json:"url,omitempty"`
	Status    int    `json:"status,omitempty"`
	User      string `json:"user,omitempty"`
	UserAgent string `json:"userAgent,omitempty"`
	Version   string `json:"version,omitempty"`
	Build     int    `json:"build,omitempty"`
	Platform  string `json:"platform,omitempty"`
	Device    string `json:"device,omitempty"`
}

var (
	// 网址里能让人登录的值
	secret = regexp.MustCompile(`(?i)([?&](?:[a-z_-]*(?:token|secret|password|key|sig|signature|auth)|code|state|ticket|pw)=)[^&#\s"']+`)
	login  = regexp.MustCompile(`(://)[^/@\s]+@`)
	// 文件路径：照片的路径里有人名、地名
	path = regexp.MustCompile(`(^|[\s"'(=:])(/[^/\s"'():,][^\s"'():,]*)`) // 不是网址里的 //
)

// hide 去掉令牌、密码和文件路径
func hide(s string) string {
	s = login.ReplaceAllString(secret.ReplaceAllString(s, "${1}***"), "$1")
	return path.ReplaceAllStringFunc(s, func(m string) string {
		sub := path.FindStringSubmatch(m)
		if strings.HasPrefix(sub[2], "/api/") { // 接口地址留着，看得出是哪个接口
			return m
		}
		return sub[1] + "<path>"
	})
}

type waiting struct {
	At   time.Time `json:"at"`
	F    Feedback  `json:"report"`
	same string
}

// Service 在后台发送；Add 马上返回
type Service struct {
	file   string                       // 没发出去的存在这里，重启也不丢；空的只放内存
	device func(context.Context) string // 这台相册的随机编号
	server string                       // 测试时换成本地的
	client *http.Client

	mu   sync.Mutex
	sent map[string]time.Time
	list []*waiting
	wake chan struct{}
}

func New(file string, device func(context.Context) string) *Service {
	return &Service{file: file, device: device, server: server, client: &http.Client{Timeout: 15 * time.Second}, wake: make(chan struct{}, 1)}
}

// on：本机开发的版本不报
func on() bool { return version.Build(version.Version) > 0 }

func sameAs(f Feedback) string {
	what := f.Message
	if f.Kind == "404" {
		what = f.URL
	}
	return f.Kind + "\n" + f.User + "\n" + what
}

// due 说这个问题现在该不该报，并记下来；拿着 mu 调用
func (s *Service) due(key string, now time.Time) bool {
	for k, t := range s.sent {
		if now.Sub(t) > time.Hour {
			delete(s.sent, k)
		}
	}
	if t, ok := s.sent[key]; ok && now.Sub(t) < again || !ok && len(s.sent) >= perHour {
		return false
	}
	if s.sent == nil {
		s.sent = map[string]time.Time{}
	}
	s.sent[key] = now
	return true
}

// Add 收下一个问题，由 Run 发出去
func (s *Service) Add(f Feedback) {
	if !on() || strings.TrimSpace(f.Message) == "" {
		return
	}
	f.Message, f.Detail, f.URL = cut(hide(f.Message), 1000), cut(hide(f.Detail), 5000), cut(hide(f.URL), 500)
	f.Version, f.Build, f.Platform = version.Version, version.Build(version.Version), "image"
	now := time.Now()
	w := &waiting{At: now, F: f, same: sameAs(f)}
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.ContainsFunc(s.list, func(x *waiting) bool { return x.same == w.same }) || f.Kind != written && !s.due(w.same, now) {
		return
	}
	s.list = append(s.list, w)
	if len(s.list) > maxWaiting { // 先丢最早的问题，再丢最早的用户反馈
		at := max(0, slices.IndexFunc(s.list, func(x *waiting) bool { return x.F.Kind != written }))
		s.list = slices.Delete(s.list, at, at+1)
	}
	s.save()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "…"
}

// Run 发送收下的问题，上次没发出去的先发；连不上时隔一会儿再试（最长 10 分钟）
func (s *Service) Run(ctx context.Context) {
	if !on() {
		return
	}
	s.run(ctx, time.Minute, 10*time.Minute)
}

func (s *Service) run(ctx context.Context, retry, most time.Duration) {
	s.load()
	wait := retry
	for {
		var later <-chan time.Time
		if err := s.flush(ctx); err == nil {
			wait = retry
		} else {
			if wait == retry && ctx.Err() == nil {
				log.Printf("report: will send later: %v", err)
			}
			later = time.After(wait)
			wait = min(wait*2, most)
		}
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-later:
		}
	}
}

// flush 按先后发出去，有一个发不出去就停下
func (s *Service) flush(ctx context.Context) error {
	for {
		s.mu.Lock()
		if len(s.list) == 0 {
			s.mu.Unlock()
			return nil
		}
		w := s.list[0]
		s.mu.Unlock()
		if err := s.send(ctx, w); err != nil {
			return err
		}
		s.mu.Lock()
		s.list = slices.DeleteFunc(s.list, func(x *waiting) bool { return x == w })
		s.save()
		s.mu.Unlock()
	}
}

// send 返回错误时稍后再试
func (s *Service) send(ctx context.Context, w *waiting) error {
	f := w.F
	if time.Since(w.At) > again { // 发布中心按收到的时间记，晚发的写上真正发生的时间
		f.Detail = strings.TrimSpace(f.Detail + "\n\nHappened " + w.At.UTC().Format("2006-01-02 15:04 UTC") + ", sent later")
	}
	if s.device != nil {
		f.Device = s.device(ctx)
	}
	status, err := s.post(ctx, "feedback", f, nil)
	switch {
	case err != nil:
		return err
	case status < 300:
		return nil
	case status == http.StatusBadRequest || status == http.StatusRequestEntityTooLarge || status == http.StatusUnprocessableEntity:
		log.Printf("report: the release center doesn't take a report (%d)", status) // 以后也不会收，不再试
		return nil
	}
	return fmt.Errorf("the release center replied %d", status)
}

// post 把 v 发到发布中心这个 App 的一个接口，回答解析进 out（可以为空）
func (s *Service) post(ctx context.Context, endpoint string, v, out any) (int, error) {
	body, err := json.Marshal(v)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.server+"/v1/"+app+"/"+endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "wanmory/"+version.Version)
	res, err := s.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<12))
	if out != nil && res.StatusCode < 300 {
		_ = json.Unmarshal(raw, out)
	}
	return res.StatusCode, nil
}

// save 把没发出去的存到磁盘；拿着 mu 调用
func (s *Service) save() {
	if s.file == "" {
		return
	}
	if len(s.list) == 0 {
		_ = os.Remove(s.file)
		return
	}
	b, err := json.Marshal(s.list)
	if err == nil {
		_ = os.MkdirAll(filepath.Dir(s.file), 0o700)
		if err = os.WriteFile(s.file+".new", b, 0o600); err == nil {
			err = os.Rename(s.file+".new", s.file)
		}
	}
	if err != nil {
		log.Printf("report: cannot keep reports: %v", err)
	}
}

// load 把上次没发出去的放到前面
func (s *Service) load() {
	if s.file == "" {
		return
	}
	b, err := os.ReadFile(s.file)
	if err != nil {
		return
	}
	var old []*waiting
	if json.Unmarshal(b, &old) != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	fresh := s.list
	s.list = nil
	for _, w := range slices.Concat(old, fresh) {
		if w == nil || w.F.Message == "" {
			continue
		}
		w.same = sameAs(w.F)
		if !slices.ContainsFunc(s.list, func(x *waiting) bool { return x.same == w.same }) {
			s.list = append(s.list, w)
		}
	}
}
