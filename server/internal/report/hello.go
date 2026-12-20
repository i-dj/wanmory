package report

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"runtime"
	"time"

	"github.com/wanmory/wanmory/server/internal/version"
)

// about 是 hello 带的东西，字段和发布中心的 /v1/<app>/hello 一样
type about struct {
	Event    string `json:"event"` // start、beat、stop
	Device   string `json:"device"`
	Version  string `json:"version"`
	Build    int    `json:"build"`
	Platform string `json:"platform"`
	Channel  string `json:"channel"`
	Timezone string `json:"timezone,omitempty"`
	OS       string `json:"os,omitempty"`
	Model    string `json:"model,omitempty"`
}

const defaultBeat = 10 * time.Minute

// Hello 启动时报一声，之后按发布中心说的间隔报在线，ctx 结束（退出）时报一声 stop。本机开发的版本不报
func (s *Service) Hello(ctx context.Context) {
	if !on() || s.device == nil {
		return
	}
	s.hello(ctx, time.Minute)
}

func (s *Service) hello(ctx context.Context, retry time.Duration) {
	event, told, quiet := "start", false, false
	for {
		every, err := s.say(ctx, event)
		wait := every
		switch {
		case ctx.Err() != nil:
		case err == nil:
			event, told, quiet = "beat", true, false
		default:
			wait = defaultBeat
			if event == "start" {
				wait = retry // 刚开机时网络可能还没好
			}
			if !quiet {
				log.Printf("report: cannot say hello: %v", err)
				quiet = true
			}
		}
		select {
		case <-ctx.Done():
			if told {
				bye, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
				defer cancel()
				_, _ = s.say(bye, "stop")
			}
			return
		case <-time.After(wait):
		}
	}
}

// say 报一声，返回发布中心说的下次间隔
func (s *Service) say(ctx context.Context, event string) (time.Duration, error) {
	device := s.device(ctx)
	if device == "" {
		return defaultBeat, fmt.Errorf("no device id yet")
	}
	a := about{Event: event, Device: device, Version: version.Version, Build: version.Build(version.Version), Platform: "image", Channel: "stable",
		Timezone: time.Local.String(), OS: runtime.GOOS + "/" + runtime.GOARCH}
	if os.Getenv("WANMORY_HOST_URL") != "" {
		a.Model = "yesnas" // 装在 YesNAS 里
	}
	var out struct {
		Every int `json:"every"`
	}
	status, err := s.post(ctx, "hello", a, &out)
	if err == nil && status != http.StatusOK {
		err = fmt.Errorf("the release center replied %d", status)
	}
	every := time.Duration(out.Every) * time.Second
	if every < time.Minute || every > 24*time.Hour {
		every = defaultBeat
	}
	return every, err
}
