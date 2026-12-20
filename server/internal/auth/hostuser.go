package auth

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

// 内嵌进 YesNAS 时，YesNAS 在每个请求上带着现在是谁登录着它（X-Host-User，就是单点登录里的 sub，"0" 是没人登录；
// 浏览器自己写的会被它去掉）。万象的登录 cookie 有自己的期限，YesNAS 换了人登录时 cookie 还是上一个人的，
// 不管的话后来的人看到的是上一个人的照片。所以对不上的当作没登录，网页会马上用 YesNAS 现在的人重新单点登录。
// 这个标头只会让登录作废、不会让谁登录，直接打开万象的人自己写一个也没有用处
const hostUserHeader = "X-Host-User"

// sessionUser 是这个请求的登录令牌对应的人；cookie 里的登录和 YesNAS 现在的人对不上时是 nil。
// 手机 App 用的 Bearer 令牌不看（它不经过 YesNAS 的登录）
func (s *Service) sessionUser(r *http.Request, token string) (*User, error) {
	u, err := s.UserBySession(r.Context(), token)
	if err != nil || u == nil {
		return u, err
	}
	host := r.Header.Get(hostUserHeader)
	if host == "" || isBearer(r) {
		return u, nil
	}
	ok, err := s.sameHostUser(r.Context(), u.ID, host)
	if err != nil || !ok {
		return nil, err
	}
	return u, nil
}

func isBearer(r *http.Request) bool {
	h := r.Header.Get("Authorization")
	return len(h) > 7 && strings.EqualFold(h[:7], "Bearer ")
}

// sameHostUser：YesNAS 的 subject 和万象的 user 是不是同一个人。绑定过的按绑定的看；
// 两边都没绑定过（用万象自己的密码登录的）不管
func (s *Service) sameHostUser(ctx context.Context, user uuid.UUID, subject string) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(bool_or(l.subject = $2 AND l.user_id = $1), count(*) = 0)
		FROM user_sso l
		WHERE (l.subject = $2 OR l.user_id = $1)
		  AND l.issuer = (SELECT value->>'issuer' FROM settings WHERE key = $3)`, user, subject, settingSSO).Scan(&ok)
	return ok, err
}
