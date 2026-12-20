package version

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTranslations(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"v0.4.9":{"en":["Album banners","Download albums"],"ja":["横幅","ダウンロード"]}}`))
	}))
	defer srv.Close()
	u := NewUpdates("yuzbit/wanmory")
	u.notes = srv.URL
	tr, err := u.translations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := tr["v0.4.9"]["ja"]; len(got) != 2 || got[1] != "ダウンロード" {
		t.Fatalf("译文不对：%v", tr)
	}

	// 官网出错时返回错误，调用方照样显示中文原文
	bad := httptest.NewServer(http.NotFoundHandler())
	defer bad.Close()
	u.notes = bad.URL
	if _, err := u.translations(context.Background()); err == nil {
		t.Fatal("官网 404 时应该返回错误")
	}
}

func TestFeedThenGitHub(t *testing.T) {
	var feedHits, ghHits int
	feedOK := true
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		feedHits++
		if !feedOK {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"releases":[
			{"version":"0.6.1","name":"v0.6.1","notes":"- a","url":"u1","published_at":"2026-11-24T00:00:00Z"},
			{"version":"0.6.2","name":"v0.6.2","notes":"- b","url":"u2","published_at":"2026-11-25T00:00:00Z","translations":{"ja":["ビー"]}},
			{"version":"bad","name":"x"}]}`))
	}))
	defer feed.Close()
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ghHits++
		_, _ = w.Write([]byte(`[{"tag_name":"v0.6.0","name":"v0.6.0","body":"- c","html_url":"u0","published_at":"2026-11-19T00:00:00Z"}]`))
	}))
	defer gh.Close()
	notes := httptest.NewServer(http.NotFoundHandler())
	defer notes.Close()

	u := NewUpdates(DefaultRepo)
	if u.feed != feedURL {
		t.Fatalf("官方仓库应该先问官网：%q", u.feed)
	}
	u.feed, u.github, u.notes = feed.URL, gh.URL, notes.URL
	u.center = notes.URL // 发布中心 404（还没在那里发布过）：照旧按官网和 GitHub

	list, _, err := u.get(context.Background(), false)
	if err != nil || len(list) != 2 || list[0].Version != "0.6.2" || list[0].Translations["ja"][0] != "ビー" || ghHits != 0 {
		t.Fatalf("官网的列表不对：%v %v（GitHub 问了 %d 次）", list, err, ghHits)
	}

	// 官网出错：退回直接问 GitHub
	feedOK = false
	list, _, err = u.get(context.Background(), true)
	if err == nil {
		u.checked = u.checked.Add(-2 * minRefresh)
		list, _, err = u.get(context.Background(), true)
	}
	if err != nil || len(list) != 1 || list[0].Version != "0.6.0" || ghHits != 1 {
		t.Fatalf("官网出错时应该问 GitHub：%v %v（GitHub 问了 %d 次）", list, err, ghHits)
	}

	// 别的仓库（自己改的版本）不问官网
	if NewUpdates("someone/fork").feed != "" {
		t.Fatal("别的仓库不该问官网")
	}
}
