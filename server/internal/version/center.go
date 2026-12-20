package version

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// 发布中心（up.yuzbit.com，YesNAS 等几个 App 共用）：官方版本先问它「最新的正式版是哪个」。
// 它的回答带 Ed25519 签名，验不过就不信；在那里撤回的版本不再提示升级，低于 minBuild 的要求必须升级。
// 问不到（连不上、还没在那里发布过）就照旧问官网和 GitHub。各版本的说明和译文还是从官网 / GitHub 取，
// 发布中心只决定最新到哪一版
const (
	centerURL      = "https://up.yuzbit.com"
	centerApp      = "wanmory"
	centerChannel  = "stable"
	centerPlatform = "image" // 用 Docker 镜像发布，登记的是镜像地址
	// 发布中心给版本清单签名的公钥（原始 32 字节，base64），和发布中心的 /v1/key 一样；那边换钥匙时这里跟着换。
	// 写在程序里：能信的版本只有这把钥匙签的
	centerKey = "Q78fRO50Ei63pOnjixkw1XsEx3rEa5EaR6/afNyfh70="
)

// Build 是版本号算出来的构建号，发布中心只比它：0.7.1 → 7001，1.2.3 → 1002003；认不出的（dev）是 0。
// 发布时登记的构建号要用同样的算法（.github/workflows/images.yml）
func Build(v string) int {
	p, ok := parse(v)
	if !ok {
		return 0
	}
	return p[0]*1_000_000 + p[1]*1_000 + p[2]
}

// centerRelease 是发布中心签过名的版本清单里用得上的部分
type centerRelease struct {
	App         string    `json:"app"`
	Version     string    `json:"version"`
	Build       int       `json:"build"`
	Notes       string    `json:"notes"`
	MinBuild    int       `json:"minBuild"`
	PublishedAt time.Time `json:"publishedAt"`
}

// SetDevice 设置这台相册的随机编号：问发布中心时带上，那边才会记下这台在用哪个版本（还有大概在哪个城市）。
// 返回空的就不带
func (u *Updates) SetDevice(fn func(context.Context) string) { u.device = fn }

// fetchCenter 问发布中心最新的正式版，验过签名才返回
func (u *Updates) fetchCenter(ctx context.Context) (*centerRelease, error) {
	q := url.Values{"platform": {centerPlatform}}
	if b := Build(Version); b > 0 {
		q.Set("build", strconv.Itoa(b))
	}
	if u.device != nil {
		if id := u.device(ctx); id != "" {
			q.Set("device", id)
			q.Set("version", Version)
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.center+"/v1/"+centerApp+"/"+centerChannel+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "wanmory/"+Version)
	res, err := u.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("release center returned %d", res.StatusCode)
	}
	var body struct {
		Manifest  string `json:"manifest"`
		Signature string `json:"signature"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&body); err != nil {
		return nil, err
	}
	return verifyCenter(u.centerKey, body.Manifest, body.Signature)
}

// verifyCenter 验签名，再解析签过名的那段文字（解析的就是验过的字节）
func verifyCenter(key, text, signature string) (*centerRelease, error) {
	pub, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return nil, errors.New("bad release center key")
	}
	sig, err := base64.StdEncoding.DecodeString(signature)
	if err != nil || !ed25519.Verify(pub, []byte(text), sig) {
		return nil, errors.New("release center signature doesn't match")
	}
	var r centerRelease
	if err := json.Unmarshal([]byte(text), &r); err != nil {
		return nil, err
	}
	if _, ok := parse(r.Version); !ok || r.App != centerApp || r.Build != Build(r.Version) {
		return nil, fmt.Errorf("release center answered an unexpected release %q", r.Version)
	}
	return &r, nil
}

// upTo 把版本列表截到发布中心说的最新版：比它新的（撤回了的、镜像还没发布好的）不提示。
// 列表里没有这一版（官网和 GitHub 都没问到）就用发布中心的说明补上
func upTo(list []Release, latest *centerRelease, repo string) []Release {
	out := []Release{}
	found := false
	for _, r := range list {
		if Newer(r.Version, latest.Version) {
			continue
		}
		found = found || !Newer(latest.Version, r.Version)
		out = append(out, r)
	}
	if !found {
		out = append([]Release{{
			Version:     latest.Version,
			Name:        "v" + latest.Version,
			Notes:       latest.Notes,
			URL:         "https://github.com/" + repo + "/releases/tag/v" + latest.Version,
			PublishedAt: latest.PublishedAt,
		}}, out...)
		sortNewest(out)
	}
	return out
}
