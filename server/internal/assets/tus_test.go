package assets

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCleanStaleUploads(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, age time.Duration) {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		os.Chtimes(p, at, at)
	}
	// 8 天没动静的上传：要清理
	write("old", 8*24*time.Hour)
	write("old.info", 8*24*time.Hour)
	// info 很旧但 1 小时前还在收数据：数据文件的修改时间才算数，不清理
	write("active", time.Hour)
	write("active.info", 8*24*time.Hour)
	// 与 tus 无关的文件：不动
	write("other.txt", 30*24*time.Hour)
	// 入库超过一天的：清理；入库不到一天的：保留，供没收到响应的客户端重连时查询
	write("finished-old", time.Hour)
	write("finished-old.info", time.Hour)
	write("finished-old.done", 25*time.Hour)
	write("finished-new", time.Hour)
	write("finished-new.info", time.Hour)
	write("finished-new.done", time.Hour)

	cleanStaleUploads(dir, time.Now())

	for name, want := range map[string]bool{
		"old": false, "old.info": false, "active": true, "active.info": true, "other.txt": true,
		"finished-old": false, "finished-old.info": false, "finished-old.done": false,
		"finished-new": true, "finished-new.info": true, "finished-new.done": true,
	} {
		_, err := os.Stat(filepath.Join(dir, name))
		if exists := err == nil; exists != want {
			t.Errorf("%s 存在 = %v，应该是 %v", name, exists, want)
		}
	}
}

// 内嵌在 YesNAS 里时，上传地址要带上 /apps/photos，不然浏览器把数据发给 YesNAS 自己
func TestUploadLocationKeepsPrefix(t *testing.T) {
	h, err := (&Service{uploadDir: func(context.Context) (string, error) { return t.TempDir(), nil }}).UploadHandler(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for prefix, want := range map[string]string{
		"":             "http://nas.local:8088/api/uploads/",
		"/apps/photos": "http://nas.local:8088/apps/photos/api/uploads/",
	} {
		r := httptest.NewRequest(http.MethodPost, UploadsPath, nil)
		r.Header.Set("Tus-Resumable", "1.0.0")
		r.Header.Set("Upload-Length", "5")
		r.Header.Set("Upload-Metadata", "filename "+base64.StdEncoding.EncodeToString([]byte("a.jpg")))
		r.Header.Set("X-Forwarded-Host", "nas.local:8088")
		r.Header.Set("X-Forwarded-Prefix", prefix)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		at := w.Header().Get("Location")
		if w.Code != http.StatusCreated || !strings.HasPrefix(at, want) {
			t.Errorf("prefix %q: %d %q, want %s…\n%s", prefix, w.Code, at, want, w.Body)
		}
	}
}
