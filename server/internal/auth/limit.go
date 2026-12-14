package auth

import (
	"fmt"
	"net"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// 登录防猜密码：放到公网上以后，有人会不停地试密码。
//   - 同一个 IP 15 分钟里输错 10 次、同一个名字 15 分钟里输错 20 次，就先不让试，回答 429「请几分钟后再试」，
//     也不再算密码哈希（每算一次要几百毫秒 CPU，被人刷登录接口时不会把机器跑满）。登录成功清掉这个 IP 和名字的记录。
//     名字的上限高一些：别人故意输错也只能让这个名字暂时登不上 15 分钟，不会一直锁死
//   - 同时算密码哈希的最多 hashSlots 个，多出来的排队
const (
	failWindow  = 15 * time.Minute
	maxIPFails  = 10
	maxNameFail = 20
)

type limiter struct {
	mu    sync.Mutex
	fails map[string][]time.Time // "ip:1.2.3.4" / "name:wang" → 输错的时间
}

var logins = &limiter{fails: map[string][]time.Time{}}

// hashSlots 限制同时算密码哈希的个数（至少 1 个，最多一半的 CPU）
var hashSlots = make(chan struct{}, max(1, runtime.NumCPU()/2))

func (l *limiter) recent(key string, now time.Time) []time.Time {
	list := l.fails[key]
	i := 0
	for i < len(list) && now.Sub(list[i]) > failWindow {
		i++
	}
	if i == len(list) {
		delete(l.fails, key)
		return nil
	}
	list = list[i:]
	l.fails[key] = list
	return list
}

// limitKeys 是一次登录要记的键：每个可能的来源 IP（见 clientIPs）各一个，再加名字
func limitKeys(ips []string, name string) map[string]int {
	keys := map[string]int{"name:" + strings.ToLower(name): maxNameFail}
	for _, ip := range ips {
		keys["ip:"+ip] = maxIPFails
	}
	return keys
}

// blocked 这些 IP、这个名字现在能不能再试；不能时返回还要等多久
func (l *limiter) blocked(ips []string, name string) (time.Duration, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	wait := time.Duration(0)
	for key, limit := range limitKeys(ips, name) {
		if list := l.recent(key, now); len(list) >= limit {
			wait = max(wait, failWindow-now.Sub(list[len(list)-limit]))
		}
	}
	return wait, wait > 0
}

func (l *limiter) fail(ips []string, name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	for key := range limitKeys(ips, name) {
		l.fails[key] = append(l.recent(key, now), now)
	}
	// 被人换着 IP、名字刷：记录太多时把过期的清掉
	if len(l.fails) > 10000 {
		for key := range l.fails {
			l.recent(key, now)
		}
	}
}

func (l *limiter) succeed(ips []string, name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for key := range limitKeys(ips, name) {
		delete(l.fails, key)
	}
}

func waitMessage(d time.Duration) string {
	return fmt.Sprintf("密码输错的次数太多了，请 %d 分钟后再试", max(1, int(d.Round(time.Minute).Minutes())))
}

// clientIP 是请求从哪来的（记登录记录、会话用），见 clientIPs
func clientIP(r *http.Request) string {
	return clientIPs(r)[0]
}

// clientIPs 是请求可能的来源 IP，登录防猜密码时每个都记。请求直接来自公网地址时只有它（伪造不了）；
// 来自本机或局域网（前面有反向代理）时，看代理加上的 X-Forwarded-For（取最后一个，是离我们最近的代理写的，
// 前面的可能是客户端自己编的）和 X-Real-IP。
// 两个都记，是因为代理一般只设其中一个，另一个原样转发客户端自己带的（Caddy 只加 X-Forwarded-For，
// 有的 nginx 配置只设 X-Real-IP）：只信一个的话，碰上另一种代理，猜密码的人每次换个假 IP 就绕过了次数限制。
// 两个都记，代理设的那个总是真的，换假 IP 也没用
func clientIPs(r *http.Request) []string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil || !(ip.IsLoopback() || ip.IsPrivate()) {
		return []string{host}
	}
	var ips []string
	add := func(v string) {
		v = strings.TrimSpace(v)
		if p := net.ParseIP(v); p != nil && !slices.Contains(ips, p.String()) {
			ips = append(ips, p.String())
		}
	}
	if f := r.Header.Values("X-Forwarded-For"); len(f) > 0 {
		parts := strings.Split(f[len(f)-1], ",")
		add(parts[len(parts)-1])
	}
	add(r.Header.Get("X-Real-IP"))
	if len(ips) == 0 {
		return []string{host}
	}
	return ips
}
