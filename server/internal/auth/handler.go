package auth

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/wanmory/wanmory/server/internal/httpx"
)

// Routes 登录相关的接口：
//
//	GET    /api/auth/state     还要不要建管理员、现在是谁登录着（没登录时 user 是 null）
//	POST   /api/auth/setup     第一次打开时建管理员，建好直接登录
//	POST   /api/auth/login     {"name", "password"} 登录
//	                           Mobile app: with "bearer": true the token is also returned in the body,
//	                           and later requests send "Authorization: Bearer <token>" instead of the cookie
//	POST   /api/auth/logout    退出登录
//	PUT    /api/auth/password  {"old", "new"} 改自己的密码
//	PUT    /api/auth/avatar    {"asset_id"} 用一张照片当自己的头像（null 是不用照片）
//	PUT    /api/auth/locale    {"locale"} 自己的界面语言（"" 是跟着浏览器）
//	GET    /api/users          家庭成员列表
//	POST   /api/users          {"name", "password"} 加家庭成员（管理员）
//	DELETE /api/users/{id}     删家庭成员（管理员）
//	PUT    /api/users/{id}/password  {"password"} 给别人重置密码（管理员）
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/auth/state", s.state)
	mux.HandleFunc("POST /api/auth/setup", s.setup)
	mux.HandleFunc("POST /api/auth/login", s.login)
	mux.HandleFunc("POST /api/auth/logout", s.logout)
	s.totpRoutes(mux) // 两步验证：登录的第二步、开启、关掉（totp_login.go）
	s.ssoRoutes(mux)  // 用 YesNAS 登录（单点登录，sso.go）
	mux.HandleFunc("PUT /api/auth/password", s.changePassword)
	mux.HandleFunc("PUT /api/auth/avatar", s.setAvatar)
	mux.HandleFunc("PUT /api/auth/avatar/image", s.uploadAvatar)
	mux.HandleFunc("PUT /api/auth/locale", s.setLocale)
	mux.HandleFunc("GET /api/users/{id}/avatar", s.serveAvatar)
	s.accountRoutes(mux)
	mux.HandleFunc("GET /api/users", s.listUsers)
	mux.HandleFunc("POST /api/users", s.admin(s.addUser))
	mux.HandleFunc("DELETE /api/users/{id}", s.admin(s.deleteUser))
	mux.HandleFunc("PUT /api/users/{id}/password", s.admin(s.resetPassword))
	mux.HandleFunc("GET /api/auth/logins", s.admin(s.logins))
}

// public 是不用登录也能访问的接口
var public = map[string]bool{
	"/api/health":            true,
	"/api/auth/state":        true,
	"/api/version":           true, // 菜单顶上显示版本号
	"/api/auth/setup":        true,
	"/api/auth/login":        true,
	"/api/auth/login/totp":   true, // 登录的第二步（两步验证），带着第一步给的票
	"/api/auth/sso/start":    true, // 跳去 YesNAS 登录
	"/api/auth/sso/callback": true, // YesNAS 登录完跳回来
	"/api/auth/sso/link":     true, // 同名账号输万象密码确认绑定，带着回调给的票
}

// AddPublic 加几个不用登录也能用的接口（别的包的，例如下载 HTTPS 的 CA 证书）。启动时调，之后不再改
func AddPublic(paths ...string) {
	for _, p := range paths {
		public[p] = true
	}
}

// guestPaths 是访客（没登录、访客模式开着）能读的接口，只有 GET。读服务器目录、设置、AI 服务、相册的私有设置、
// 「最近删除」都不在里面；改东西的接口一个都不给（回答 403「访客只能浏览」）。
// 访客在别的地方和「谁都不是」一样：看不到任何人隐藏的照片、私有相册，只给部分成员看的共享相册也看不到。
// 成员名单（/api/users：名字、谁是管理员）也不给访客
var guestPaths = []string{
	"/api/assets", "/api/assets/changes", "/api/assets/dates", "/api/assets/points", "/api/assets/stats",
	"/api/assets/summary", "/api/albums", "/api/albums/values", "/api/people", "/api/faces/status",
	"/api/search/options",
}

// guestPrefixes 是带 ID 的：照片的缩略图、预览、原图、详情，人物页，人脸小图
var guestPrefixes = []string{"/api/assets/", "/api/people/", "/api/faces/"}

func guestAllowed(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	if r.URL.Query().Get("view") == "deleted" { // 最近删除
		return false
	}
	p := r.URL.Path
	for _, g := range guestPaths {
		if p == g {
			return true
		}
	}
	if strings.HasPrefix(p, "/api/users/") && strings.HasSuffix(p, "/avatar") { // 成员的头像图片
		return true
	}
	for _, g := range guestPrefixes {
		if strings.HasPrefix(p, g) && !strings.HasSuffix(p, "/privacy") {
			return true
		}
	}
	return false
}

// Middleware 拦住没登录的 /api 请求（401）；登录了的把人放进 context。网页本身（/api 以外）不拦，
// 打开网页先显示登录页，登录后才去请求数据。访客模式开着时，没登录的人能只读浏览（见 guestPaths），
// 请求里没有人（UserFrom 是 nil）
func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") || public[r.URL.Path] {
			if token := currentToken(r); token != "" {
				if u, _ := s.sessionUser(r, token); u != nil {
					r = r.WithContext(WithUser(r.Context(), u))
				}
			}
			next.ServeHTTP(w, r)
			return
		}
		if u, claimed := s.importUser(r.Context(), r); claimed { // YesNAS 代人上传，见 importer.go
			if u == nil {
				httpx.Error(w, http.StatusUnauthorized, "代人上传的令牌或成员不对")
				return
			}
			next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), u)))
			return
		}
		token := currentToken(r)
		if token == "" {
			s.guestOr401(w, r, next, "请先登录")
			return
		}
		u, err := s.sessionUser(r, token)
		if err != nil {
			httpx.InternalError(w, err)
			return
		}
		if u == nil {
			s.guestOr401(w, r, next, "登录已过期，请重新登录")
			return
		}
		s.noteDevice(r.Context(), token, r)
		if IsDemo(u) { // 演示账号不能改密码、退出其他设备、删除东西（刚传的照片、刚建的相册除外），见 demo.go
			blocked, del := demoBlocked(r)
			if !blocked && (len(del.assets) > 0 || del.album != "") {
				ok, err := s.recentlyMine(r.Context(), u.ID, del)
				if err != nil {
					httpx.InternalError(w, err)
					return
				}
				blocked = !ok
			}
			if blocked {
				httpx.Error(w, http.StatusForbidden, demoForbidden)
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), u)))
	})
}

// guestOr401：访客模式开着、是访客能读的就放行（没有人），访客想改东西回答 403；访客模式关着回答 401（网页回到登录页）
func (s *Service) guestOr401(w http.ResponseWriter, r *http.Request, next http.Handler, msg string) {
	if !s.guestOn(r.Context()) {
		httpx.Error(w, http.StatusUnauthorized, msg)
		return
	}
	if !guestAllowed(r) {
		httpx.Error(w, http.StatusForbidden, "访客只能浏览，登录后才能修改")
		return
	}
	next.ServeHTTP(w, r)
}

func (s *Service) admin(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if u := UserFrom(r.Context()); u == nil || !u.IsAdmin {
			httpx.Error(w, http.StatusForbidden, "只有管理员能管理成员")
			return
		}
		h(w, r)
	}
}

func (s *Service) state(w http.ResponseWriter, r *http.Request) {
	need, err := s.SetupNeeded(r.Context())
	if err != nil {
		httpx.InternalError(w, err)
		return
	}
	if c, err := s.loadSSO(r.Context()); need && err == nil && c.enabled() {
		need = false // 单点登录开着：第一个从 YesNAS 进来的人新建（YesNAS 的管理员在这里也是管理员），不用先建管理员
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"setup_needed": need, "user": UserFrom(r.Context()), "guest": !need && s.guestOn(r.Context()),
		"sso": s.ssoStatus(r.Context()), // 单点登录：{enabled, auto}，登录页用
	})
}

type credentials struct {
	Name     string `json:"name"`
	Password string `json:"password"`
	// Remember 是「记住登录状态」：不带或 true 时记住 90 天；false 时（别人的电脑）关了浏览器就退出
	Remember *bool `json:"remember"`
	// Bearer is set by the mobile app: the session token is also returned in the JSON body
	// so the app can send it as "Authorization: Bearer". Web pages never ask for it (the cookie is HttpOnly).
	Bearer bool `json:"bearer"`
}

func (c credentials) remember() bool { return c.Remember == nil || *c.Remember }

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(v); err != nil {
		httpx.Error(w, http.StatusBadRequest, "请求格式不对")
		return false
	}
	return true
}

func (s *Service) setup(w http.ResponseWriter, r *http.Request) {
	var c credentials
	if !decode(w, r, &c) {
		return
	}
	u, err := s.Setup(r.Context(), c.Name, c.Password)
	if s.fail(w, err) {
		return
	}
	log.Printf("auth: created admin %q", u.Name)
	s.startSession(w, r, c.Name, c.Password, true, c.Bearer)
}

func (s *Service) login(w http.ResponseWriter, r *http.Request) {
	var c credentials
	if !decode(w, r, &c) {
		return
	}
	s.startSession(w, r, c.Name, c.Password, c.remember(), c.Bearer)
}

// startSession 登录并发 cookie。remember 时 cookie 和会话都记 90 天；不记住时 cookie 不写过期时间
// （浏览器关了就没了），服务器上的会话也只留 12 小时
func (s *Service) startSession(w http.ResponseWriter, r *http.Request, name, password string, remember, bearer bool) {
	ttl := sessionTTL
	if !remember {
		ttl = shortTTL
	}
	// 输错太多次的 IP、名字先不让试（见 limit.go），同时算密码哈希的个数有上限
	ips := clientIPs(r)
	if wait, blocked := logins.blocked(ips, name); blocked {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		httpx.Error(w, http.StatusTooManyRequests, waitMessage(wait))
		return
	}
	hashSlots <- struct{}{}
	u, token, err := s.Login(r.Context(), name, password, ttl)
	<-hashSlots
	if errors.Is(err, ErrBadLogin) {
		logins.fail(ips, name)
		s.noteLogin(r.Context(), r, name, false)
	}
	if s.fail(w, err) {
		return
	}
	// 开着两步验证：密码对了还不算登录，刚建的会话作废，给一张票让网页接着要验证码（见 totp_login.go）。
	// 这时也不清掉输错的次数，免得知道密码的人靠反复输密码一直猜验证码
	if on, err := s.totpEnabled(r.Context(), u.ID); err != nil || on {
		_ = s.Logout(r.Context(), token)
		if err != nil {
			httpx.InternalError(w, err)
			return
		}
		ticket, err := newTicket(u, remember, bearer)
		if err != nil {
			httpx.InternalError(w, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"totp_required": true, "ticket": ticket})
		return
	}
	logins.succeed(ips, name)
	s.noteLogin(r.Context(), r, u.Name, true)
	s.issueCookie(w, r, token, remember)
	httpx.JSON(w, http.StatusOK, loginResponse(u, token, bearer))
}

// loginResponse is the body of a successful sign-in; the token is only included for the mobile app.
func loginResponse(u *User, token string, bearer bool) map[string]any {
	resp := map[string]any{"user": u}
	if bearer {
		resp["token"] = token
	}
	return resp
}

// issueCookie 发登录 cookie。remember 时记 90 天；不记住时不写过期时间（浏览器关了就没了）
func (s *Service) issueCookie(w http.ResponseWriter, r *http.Request, token string, remember bool) {
	cookie := &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true, // 网页里的脚本读不到，被注入了脚本也偷不走
		SameSite: http.SameSiteLaxMode,
		// 用 HTTPS 打开时只在 HTTPS 下发送；前面是反向代理（HTTPS 在代理那里）时看它转过来的 X-Forwarded-Proto
		Secure: r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"),
	}
	if remember {
		cookie.Expires = time.Now().Add(sessionTTL)
	}
	http.SetCookie(w, cookie)
	s.noteDevice(r.Context(), token, r)
}

func (s *Service) logout(w http.ResponseWriter, r *http.Request) {
	if token := currentToken(r); token != "" {
		if err := s.Logout(r.Context(), token); err != nil {
			httpx.InternalError(w, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) changePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	if !decode(w, r, &req) {
		return
	}
	u := UserFrom(r.Context())
	ok, err := s.CheckPassword(r.Context(), u.ID, req.Old)
	if err != nil {
		httpx.InternalError(w, err)
		return
	}
	if !ok {
		httpx.Error(w, http.StatusBadRequest, "原来的密码不对")
		return
	}
	if s.fail(w, s.SetPassword(r.Context(), u.ID, req.New, currentToken(r))) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) setAvatar(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AssetID *uuid.UUID `json:"asset_id"`
		Cartoon string     `json:"cartoon"` // 卡通头像的名字，见 avatar.go
	}
	if !decode(w, r, &req) {
		return
	}
	u := UserFrom(r.Context())
	if req.Cartoon != "" {
		s.setCartoon(w, r, u, req.Cartoon)
		return
	}
	if err := s.SetAvatar(r.Context(), u.ID, req.AssetID); errors.Is(err, ErrNotFound) {
		httpx.Error(w, http.StatusBadRequest, "这张照片不能当头像")
		return
	} else if err != nil {
		httpx.InternalError(w, err)
		return
	}
	updated := *u
	updated.Avatar, updated.AvatarStyle = req.AssetID, ""
	httpx.JSON(w, http.StatusOK, map[string]any{"user": updated})
}

func (s *Service) listUsers(w http.ResponseWriter, r *http.Request) {
	list, err := s.Users(r.Context())
	if err != nil {
		httpx.InternalError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, list)
}

// addUser：POST /api/users，{"name", "password", "admin"}，admin 为 true 时新成员也是管理员
func (s *Service) addUser(w http.ResponseWriter, r *http.Request) {
	var c struct {
		credentials
		Admin bool `json:"admin"`
	}
	if !decode(w, r, &c) {
		return
	}
	u, err := s.AddUser(r.Context(), c.Name, c.Password, c.Admin)
	if s.fail(w, err) {
		return
	}
	httpx.JSON(w, http.StatusCreated, u)
}

func (s *Service) deleteUser(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "ID 格式不对")
		return
	}
	if id == UserID(r.Context()) {
		httpx.Error(w, http.StatusBadRequest, "不能删除自己")
		return
	}
	if s.fail(w, s.DeleteUser(r.Context(), id)) {
		return
	}
	s.removeAvatarFile(id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) resetPassword(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "ID 格式不对")
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if !decode(w, r, &req) {
		return
	}
	// 管理员重置：这个人所有设备上的登录失效，两步验证也关掉，要本人重新开启
	if s.fail(w, s.ResetPassword(r.Context(), id, req.Password)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// fail 把出错变成合适的回答；没出错返回 false
func (s *Service) fail(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrBadLogin):
		httpx.Error(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, ErrNotFound):
		httpx.Error(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrSetupDone), errors.Is(err, ErrNameTaken):
		httpx.Error(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrLastAdmin), errors.Is(err, ErrWeakPassword), errors.Is(err, ErrBadName):
		httpx.Error(w, http.StatusBadRequest, err.Error())
	default:
		httpx.InternalError(w, err)
	}
	return true
}

// AdminOnly 包一层：只有管理员能用（别的包的接口用，例如系统设置、浏览服务器目录）；不是管理员回答 403
func AdminOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if u := UserFrom(r.Context()); u == nil || !u.IsAdmin {
			httpx.Error(w, http.StatusForbidden, "只有管理员能做这件事")
			return
		}
		h(w, r)
	}
}

// locales 是网页支持的界面语言（和 web/src/i18n 的 LOCALES 一致）
var locales = map[string]bool{
	"en": true, "zh-CN": true, "zh-TW": true, "ja": true, "ko": true, "de": true,
	"fr": true, "es": true, "pt-BR": true, "ru": true, "it": true, "vi": true,
}

// setLocale：PUT /api/auth/locale {"locale": "ja"}，存自己的界面语言；"" 是跟着浏览器
func (s *Service) setLocale(w http.ResponseWriter, r *http.Request) {
	u := UserFrom(r.Context())
	if u == nil {
		httpx.Error(w, http.StatusUnauthorized, "还没登录")
		return
	}
	var req struct {
		Locale string `json:"locale"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Locale != "" && !locales[req.Locale] {
		httpx.Error(w, http.StatusBadRequest, "不支持这种语言")
		return
	}
	if _, err := s.db.ExecContext(r.Context(), `UPDATE users SET locale = $2 WHERE id = $1`, u.ID, req.Locale); err != nil {
		httpx.InternalError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
