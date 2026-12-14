package httpx

import (
	"net/http"
	"net/url"
	"strings"
)

// SecureHeaders 给所有回答加上安全相关的头：
//   - X-Content-Type-Options: nosniff：浏览器不去「猜」文件类型，按服务器说的来；
//   - 不让别的网站把相册嵌进自己的页面（X-Frame-Options、frame-ancestors），防止骗人点按钮；
//   - Referrer-Policy: same-origin：点开外面的链接时不把相册的网址带过去；
//   - /api/ 下的回答（照片、视频、头像、JSON）加 CSP sandbox：就算有人上传了伪装成照片的网页、被直接打开，
//     里面的脚本也不会运行，拿不到登录状态；
//   - 别的网站（包括同一台机器别的端口、同一个域名下别的子域名）借着浏览器里的登录状态发来的改东西的请求
//     （POST、PUT、PATCH、DELETE）一律拒绝（防 CSRF），见 crossSite。手机 App 和命令行不带这些头，不受影响
func SecureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "same-origin")
		if strings.HasPrefix(r.URL.Path, "/api/") && crossSite(r) {
			Error(w, http.StatusForbidden, "不接受别的网站发来的请求")
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; media-src 'self'; frame-ancestors 'self'")
		} else {
			h.Set("Content-Security-Policy", "frame-ancestors 'self'")
		}
		next.ServeHTTP(w, r)
	})
}

// crossSite 判断改东西的请求是不是浏览器从别的网站发来的。新浏览器带 Sec-Fetch-Site，
// same-origin（自己的网页）和 none（地址栏直接打开）才算自己人；老浏览器没有这个头时看 Origin 和 Host 是不是同一个
func crossSite(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site != "same-origin" && site != "none"
	}
	origin := r.Header.Get("Origin")
	if origin == "" || origin == "null" {
		return origin == "null" // 沙箱里的页面、file:// 发来的
	}
	u, err := url.Parse(origin)
	return err != nil || !strings.EqualFold(u.Host, r.Host)
}
