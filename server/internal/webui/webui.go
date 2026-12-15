// Package webui 把前端打包结果（web/dist）嵌进 Go 程序，由后端直接提供网页，部署时不需要 Node。
//
// make web 会把 web/dist 复制到这里的 dist/，然后再编译 Go。dist/ 里只有 .gitkeep 时，
// 程序照样能编译和运行，只是访问网页会提示先构建前端。
//
// dist/yesnas/ 是内嵌进 YesNAS 的版本（见 web/src/lib/base.ts）：经过 YesNAS 的反向代理打开时
// （带着 X-Forwarded-Prefix，例如 /apps/photos）给它，并在 index.html 里写上 <base href="/apps/photos/">，
// 网页里相对的地址就都落在这个前缀下面。它没有自己的 public 文件（音乐、图标），找不到时用 dist/ 里的
package webui

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/wanmory/wanmory/server/internal/httpx"
)

//go:embed all:dist
var embedded embed.FS

// Handler 提供前端页面。找不到的路径一律返回 index.html，交给前端路由处理；
// /api/ 开头的路径不会走到这里（没匹配上的 API 返回 404）。
func Handler() http.Handler {
	dist, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err)
	}
	index, err := fs.ReadFile(dist, "index.html")
	if err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "前端还没有构建：先运行 make web，再重新编译后端", http.StatusServiceUnavailable)
		})
	}
	inner, _ := fs.Sub(dist, "yesnas")
	innerIndex, _ := fs.ReadFile(inner, "index.html") // 没有时（只打包了单独运行的版本）经过代理也给普通版

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		prefix := httpx.Prefix(r)
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name != "" && name != "index.html" {
			if prefix != "" && innerIndex != nil && serveFile(w, r, inner, name) {
				return
			}
			if serveFile(w, r, dist, name) {
				return
			}
		}

		// index.html 不缓存，这样前端更新后刷新页面就能拿到新版本
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if prefix != "" && innerIndex != nil {
			w.Write(withBase(innerIndex, prefix))
			return
		}
		w.Write(index)
	})
}

// serveFile 给出 files 里的文件 name，没有这个文件时返回 false
func serveFile(w http.ResponseWriter, r *http.Request, files fs.FS, name string) bool {
	st, err := fs.Stat(files, name)
	if err != nil || st.IsDir() {
		return false
	}
	// Vite 打包出来的 assets/ 文件名带内容哈希，内容变了文件名就变，可以永久缓存
	if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	http.ServeFileFS(w, r, files, name)
	return true
}

// withBase 在 <head> 后面插上 <base href="前缀/">（前缀只有字母、数字和 /._~-，见 httpx.Prefix，不用转义）
func withBase(index []byte, prefix string) []byte {
	tag := []byte(`<head>`)
	i := bytes.Index(index, tag)
	if i < 0 {
		return index
	}
	i += len(tag)
	out := make([]byte, 0, len(index)+len(prefix)+32)
	out = append(out, index[:i]...)
	out = append(out, `<base href="`+prefix+`/">`...)
	return append(out, index[i:]...)
}
