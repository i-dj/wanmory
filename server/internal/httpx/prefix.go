package httpx

import (
	"net/http"
	"regexp"
	"strings"
)

// prefixPattern 是能接受的路径前缀：/apps/photos 这样，一段段的字母、数字和 . _ ~ -
var prefixPattern = regexp.MustCompile(`^(/[A-Za-z0-9._~-]+)+$`)

// Prefix 是反向代理把万象挂在的路径（例如内嵌进 YesNAS 时的 /apps/photos），代理在 X-Forwarded-Prefix 里告诉我们，
// 转过来的请求地址已经去掉了这一段。没经过代理或者头不合规时是空的。
// 只用来拼这个请求自己用的地址（登录回调、跳转、网页里的 <base>），别人伪造了也只影响他自己
func Prefix(r *http.Request) string {
	p := strings.TrimRight(r.Header.Get("X-Forwarded-Prefix"), "/")
	if !prefixPattern.MatchString(p) {
		return ""
	}
	for _, seg := range strings.Split(p[1:], "/") {
		if strings.Trim(seg, ".") == "" {
			return "" // . 和 .. 不算
		}
	}
	return p
}
