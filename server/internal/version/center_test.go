package version

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBuild(t *testing.T) {
	for v, want := range map[string]int{"0.7.1": 7001, "v1.2.3": 1002003, "0.10.0": 10000, "dev": 0} {
		if got := Build(v); got != want {
			t.Errorf("Build(%q) = %d, want %d", v, got, want)
		}
	}
}

func TestCenter(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	answer := func(m map[string]any, signer ed25519.PrivateKey) []byte {
		text, _ := json.Marshal(m)
		out, _ := json.Marshal(map[string]string{"manifest": string(text), "signature": base64.StdEncoding.EncodeToString(ed25519.Sign(signer, text))})
		return out
	}
	release := func(v string, minBuild int) map[string]any {
		return map[string]any{"app": "wanmory", "version": v, "build": Build(v), "notes": "- center " + v, "minBuild": minBuild, "publishedAt": "2026-12-01T00:00:00Z"}
	}
	var body []byte
	var asked map[string][]string
	center := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Query()
		if body == nil {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	defer center.Close()
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"releases":[
			{"version":"0.6.1","name":"v0.6.1","notes":"- a","published_at":"2026-11-24T00:00:00Z"},
			{"version":"0.6.2","name":"v0.6.2","notes":"- b","published_at":"2026-11-25T00:00:00Z","translations":{"ja":["ビー"]}}]}`))
	}))
	defer feed.Close()

	old := Version
	Version = "0.6.0"
	defer func() { Version = old }()
	u := NewUpdates(DefaultRepo)
	if u.center != centerURL {
		t.Fatalf("官方版本应该先问发布中心：%q", u.center)
	}
	u.center, u.centerKey, u.feed = center.URL, base64.StdEncoding.EncodeToString(pub), feed.URL
	fresh := func() []Release {
		u.checked = u.checked.Add(-cacheFor)
		list, _, err := u.get(context.Background(), false)
		if err != nil {
			t.Fatal(err)
		}
		return list
	}

	// 发布中心说最新是 0.6.1：0.6.2（撤回了）不提示；没开统计不带 device
	body = answer(release("0.6.1", 0), key)
	if list := fresh(); len(list) != 1 || list[0].Version != "0.6.1" || list[0].Notes != "- a" {
		t.Fatalf("应该截到 0.6.1，说明用官网的：%v", list)
	}
	if asked["build"][0] != "6000" || asked["platform"][0] != "image" || asked["device"] != nil {
		t.Fatalf("问发布中心的参数不对：%v", asked)
	}

	// 官网还没有的版本：用发布中心的说明补上；打开统计后带上编号和版本
	u.SetDevice(func(context.Context) string { return "abc" })
	body = answer(release("0.6.3", 6002), key)
	list := fresh()
	if len(list) != 3 || list[0].Version != "0.6.3" || list[0].Notes != "- center 0.6.3" || list[1].Translations["ja"][0] != "ビー" {
		t.Fatalf("应该补上 0.6.3：%v", list)
	}
	if asked["device"][0] != "abc" || asked["version"][0] != "0.6.0" || u.minBuild != 6002 {
		t.Fatalf("统计参数或 minBuild 不对：%v %d", asked, u.minBuild)
	}

	// 签名不对：不信它，照旧按官网
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	body = answer(release("0.6.1", 0), other)
	if list := fresh(); len(list) != 2 || list[0].Version != "0.6.2" {
		t.Fatalf("签名不对时应该按官网：%v", list)
	}

	// 发布中心连不上 / 没发布过：照旧按官网
	body = nil
	if list := fresh(); len(list) != 2 {
		t.Fatalf("发布中心 404 时应该按官网：%v", list)
	}

	// 别的仓库（自己改的版本）不问发布中心
	if NewUpdates("someone/fork").center != "" {
		t.Fatal("别的仓库不该问发布中心")
	}
}
