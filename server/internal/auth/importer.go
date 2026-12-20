package auth

// 代人上传（从 NAS 导入）：YesNAS 替用户把 NAS 上的文件夹导进相册时，在服务器上用 YesNAS 里已经登录的那个人的身份
// 往 /api/uploads/ 传文件。YesNAS 查过这个人能不能读那个文件夹；相册只认两样：
//   - 请求头 X-Import-Token 和环境变量 WANMORY_IMPORT_TOKEN 一样（没设这个环境变量就整个功能关着）
//   - 请求头 X-On-Behalf-Of 是相册里已有的成员名（不分大小写）
// 只开给下面 importPaths 里的接口：/api/uploads/（tus 上传）、/api/sources（照片来源）、/api/settings（服务器设置）、
// /api/ai/（AI 服务）、/api/perf（后台处理），别的接口一律不认这个令牌。YesNAS 的「个人设置」「系统设置」里的「照片」就是用这些接口，
// 管理员才能改的项，相册照旧看这个成员在相册里是不是管理员；传上来的照片和这个成员自己传的一样（上传人是他）。

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

const (
	importTokenHeader = "X-Import-Token"
	importUserHeader  = "X-On-Behalf-Of"
)

var importPaths = []string{"/api/uploads/", "/api/sources", "/api/settings", "/api/ai/", "/api/perf"}

func importAllowed(path string) bool {
	for _, p := range importPaths {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// SetImportToken 设置代人上传用的令牌（环境变量 WANMORY_IMPORT_TOKEN）；空的就是关着
func (s *Service) SetImportToken(token string) { s.importToken = token }

// importUser 看这个请求是不是 YesNAS 代人上传：是的话返回这个成员；令牌不对、没有这个成员时返回 nil
func (s *Service) importUser(ctx context.Context, r *http.Request) (*User, bool) {
	if s.importToken == "" || !importAllowed(r.URL.Path) {
		return nil, false
	}
	got := r.Header.Get(importTokenHeader)
	if got == "" {
		return nil, false // 没带令牌：走平常的登录
	}
	if subtle.ConstantTimeCompare([]byte(got), []byte(s.importToken)) != 1 {
		return nil, true // 带了但不对：直接拒绝，不退回去用登录态
	}
	name := strings.TrimSpace(r.Header.Get(importUserHeader))
	if name == "" {
		return nil, true
	}
	var u User
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, is_admin, avatar_id, avatar_style, created_at, locale FROM users WHERE lower(name) = lower($1)`, name).
		Scan(&u.ID, &u.Name, &u.IsAdmin, &u.Avatar, &u.AvatarStyle, &u.CreatedAt, &u.Locale)
	if errors.Is(err, sql.ErrNoRows) || err != nil {
		return nil, true
	}
	return &u, true
}
