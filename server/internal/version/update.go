package version

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/wanmory/wanmory/server/internal/auth"
	"github.com/wanmory/wanmory/server/internal/httpx"
)

// 多久向 GitHub 问一次有没有新版本（没登录的 GitHub 接口一小时只能问 60 次）；点「检查更新」时最快一分钟一次
const (
	cacheFor   = 6 * time.Hour
	minRefresh = time.Minute
)

// DefaultRepo 是官方版本所在的仓库。检查它的新版本时先问官网（feedURL），问不到再直接问 GitHub
const DefaultRepo = "yuzbit/wanmory"

// feedURL 是官网上的版本列表（website/api/updates.ts）：GitHub 上已经发布的版本（镜像推上去以后才发布），
// 合好了各语言的译文。官网替我们问 GitHub 并缓存，相册只连 wanmory.com：
// GitHub 在有些地方连不上，没登录的接口每个 IP 一小时也只能问 60 次
const feedURL = "https://wanmory.com/api/updates"

// notesURL 是官网构建时生成的更新说明译文（见 website/scripts/prerender.mjs）：{"v0.4.9": {"en": [...], "ja": [...]}}，
// 每条和 CHANGELOG.md 里的一条对应。取不到也没关系，网页显示 GitHub Release 里的中文原文
const notesURL = "https://wanmory.com/releases.json"

// Release 是 GitHub 上发布的一个版本：说明是发布时从 CHANGELOG.md 里摘出来的那一段（Markdown），
// Translations 是官网上这段说明的译文，按语言（和网页的语言代码一样），一条对一条
type Release struct {
	Version      string              `json:"version"`
	Name         string              `json:"name"`
	Notes        string              `json:"notes"`
	Translations map[string][]string `json:"translations,omitempty"`
	URL          string              `json:"url"`
	PublishedAt  time.Time           `json:"published_at"`
}

// Updates 查有没有比自己新的版本。repo 是 owner/name，空的时候不检查（WANMORY_UPDATE_REPO=""）；
// 官方仓库先问官网（见 feedURL），别的仓库（自己改的版本）直接问 GitHub
type Updates struct {
	repo    string
	feed    string // 官网的版本列表，空的时候（别的仓库）直接问 GitHub；测试时换成本地的
	github  string // GitHub 接口的地址，测试时换成本地的
	notes   string // 更新说明译文的地址，测试时换成本地的
	client  *http.Client
	mu      sync.Mutex
	list    []Release
	checked time.Time
	err     error

	center    string                       // 发布中心（center.go），空的时候（别的仓库）不问；测试时换成本地的
	centerKey string                       // 发布中心的公钥，测试时换成测试用的
	device    func(context.Context) string // 这台相册的随机编号，见 SetDevice
	minBuild  int                          // 发布中心说低于它的必须升级
}

func NewUpdates(repo string) *Updates {
	u := &Updates{repo: repo, github: "https://api.github.com", notes: notesURL, client: &http.Client{Timeout: 10 * time.Second}}
	if repo == DefaultRepo {
		u.feed = feedURL
		u.center, u.centerKey = centerURL, centerKey // 别的仓库（自己改的版本）不在发布中心发布，不问
	}
	return u
}

// Routes：
//
//	GET /api/version          {"version": "0.2.1"}，访客也能看（菜单顶上显示）
//	GET /api/system/update    现在的版本、GitHub 上比它新的版本和说明；?refresh=1 马上去问（登录后才能看）
func (u *Updates) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, http.StatusOK, map[string]string{"version": Version})
	})
	mux.HandleFunc("GET /api/system/update", u.status)
}

func (u *Updates) status(w http.ResponseWriter, r *http.Request) {
	if auth.UserFrom(r.Context()) == nil {
		httpx.Error(w, http.StatusUnauthorized, "请先登录")
		return
	}
	resp := map[string]any{"current": Version, "repo": u.repo, "releases": []Release{}, "update_available": false}
	if u.repo == "" {
		resp["error"] = "没有开检查更新（WANMORY_UPDATE_REPO 是空的）"
		httpx.JSON(w, http.StatusOK, resp)
		return
	}
	list, checked, err := u.get(r.Context(), r.URL.Query().Get("refresh") == "1")
	if err != nil {
		resp["error"] = "连不上 GitHub，检查不了更新：" + err.Error()
	}
	if !checked.IsZero() {
		resp["checked_at"] = checked
	}
	if len(list) > 0 {
		resp["latest"] = list[0]
	}
	// 比现在新的那几版，新的在前：跳了好几版时每一版的说明都看得到
	newer := []Release{}
	for _, rel := range list {
		if Newer(rel.Version, Version) {
			newer = append(newer, rel)
		}
	}
	resp["releases"] = newer
	resp["update_available"] = len(newer) > 0 && Version != "dev"
	// 发布中心要求低于某一版的必须升级（例如修了安全问题）
	u.mu.Lock()
	resp["required"] = len(newer) > 0 && Build(Version) > 0 && Build(Version) < u.minBuild
	u.mu.Unlock()
	httpx.JSON(w, http.StatusOK, resp)
}

// get 返回缓存的版本列表，过期了（或者要刷新、离上次超过一分钟）再去问：先问官网，问不到再直接问 GitHub
func (u *Updates) get(ctx context.Context, refresh bool) ([]Release, time.Time, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	age := time.Since(u.checked)
	if !u.checked.IsZero() && age < cacheFor && (!refresh || age < minRefresh) {
		return u.list, u.checked, u.err
	}
	list, checked, err := u.fetchAll(ctx)
	if u.center == "" {
		return list, checked, err
	}
	latest, cerr := u.fetchCenter(ctx)
	if cerr != nil {
		log.Printf("update: cannot ask the release center, going by the website and GitHub: %v", cerr)
		return list, checked, err
	}
	// 发布中心说了算：最新到哪一版、低于哪一版必须升级；官网和 GitHub 都问不到时用它的说明
	u.list, u.err, u.minBuild = upTo(list, latest, u.repo), nil, latest.MinBuild
	return u.list, u.checked, nil
}

// fetchAll 问官网，问不到再直接问 GitHub，结果记下来
func (u *Updates) fetchAll(ctx context.Context) ([]Release, time.Time, error) {
	if u.feed != "" {
		list, err := u.fetchFeed(ctx)
		if err == nil {
			u.checked, u.err, u.list = time.Now(), nil, list
			return u.list, u.checked, nil
		}
		log.Printf("update: cannot reach %s, asking GitHub directly: %v", u.feed, err)
	}
	list, err := u.fetch(ctx)
	u.checked = time.Now()
	u.err = err
	if err == nil {
		if tr, err := u.translations(ctx); err == nil {
			for i := range list {
				list[i].Translations = tr["v"+list[i].Version]
			}
		} else {
			log.Printf("update: cannot fetch translated release notes, showing the original: %v", err)
		}
		u.list = list
	}
	return u.list, u.checked, err
}

// fetchFeed 从官网取版本列表（已经排好序、带着译文）
func (u *Updates) fetchFeed(ctx context.Context) ([]Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.feed, nil)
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
		return nil, fmt.Errorf("website returned %d", res.StatusCode)
	}
	var body struct {
		Releases []Release `json:"releases"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&body); err != nil {
		return nil, err
	}
	// 只信格式对的版本号；按版本号重新排一遍，新的在前
	list := []Release{}
	for _, r := range body.Releases {
		if _, ok := parse(r.Version); ok {
			list = append(list, r)
		}
	}
	if len(list) == 0 {
		return nil, errors.New("the website listed no releases")
	}
	sortNewest(list)
	return list, nil
}

// sortNewest 按版本号排，新的在前
func sortNewest(list []Release) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && Newer(list[j].Version, list[j-1].Version); j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
}

// translations 从官网取更新说明的译文
func (u *Updates) translations(ctx context.Context) (map[string]map[string][]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.notes, nil)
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
		return nil, fmt.Errorf("website returned %d", res.StatusCode)
	}
	var out map[string]map[string][]string
	return out, json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&out)
}

func (u *Updates) fetch(ctx context.Context) ([]Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		u.github+"/repos/"+u.repo+"/releases?per_page=20", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "wanmory/"+Version)
	res, err := u.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub returned %d", res.StatusCode)
	}
	var raw []struct {
		TagName     string    `json:"tag_name"`
		Name        string    `json:"name"`
		Body        string    `json:"body"`
		HTMLURL     string    `json:"html_url"`
		Draft       bool      `json:"draft"`
		Prerelease  bool      `json:"prerelease"`
		PublishedAt time.Time `json:"published_at"`
	}
	if err := json.NewDecoder(res.Body).Decode(&raw); err != nil {
		return nil, err
	}
	list := []Release{}
	for _, r := range raw {
		v := strings.TrimPrefix(r.TagName, "v")
		if r.Draft || r.Prerelease {
			continue
		}
		if _, ok := parse(v); !ok {
			continue
		}
		list = append(list, Release{Version: v, Name: r.Name, Notes: r.Body, URL: r.HTMLURL, PublishedAt: r.PublishedAt})
	}
	sortNewest(list) // GitHub 按发布时间排，补发旧版本时会乱
	return list, nil
}
