package auth

// 单点登录（OpenID Connect）：用 YesNAS 的账号登录万象，不用再输一次密码。
//
// 管理员在 YesNAS「系统 → 用户 → 单点登录」里添加应用，回调地址填万象设置页上显示的那个
// （https://相册地址/api/auth/sso/callback），拿到发行者地址、客户端 ID、客户端密钥，填进万象的「系统设置 → 单点登录」。
// 之后：
//   - 登录页多一个「用 YesNAS 登录」；开着「自动登录」时，没登录的人打开万象直接跳去 YesNAS，
//     在 YesNAS 里已经登录着就马上带着身份回来，看起来就是点开即用
//   - 账号按 YesNAS 的用户编号（sub，改名也不变）对应。第一次登录时：万象里没有同名成员就新建一个
//     （YesNAS 的管理员在万象里也是管理员）；有同名的（不分大小写），要先输一次那个账号的万象密码才绑定，
//     别人不能靠在 YesNAS 里起个同样的名字接管万象的账号
//   - 用的是授权码流程 + PKCE + state + nonce；身份令牌（id_token）用 YesNAS 公布的公钥（jwks）验签，
//     再核对发行者、客户端 ID、过期时间、nonce
//   - 单点登录进来的不再要万象自己的两步验证（YesNAS 那边有自己的验证），新建的账号没有万象密码，
//     要用密码登录时请管理员在「成员」里给他设一个

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/wanmory/wanmory/server/internal/httpx"
)

// settingSSO 是单点登录的配置，存在 settings 表里（不在设置页的通用列表里：密钥不能回给网页）
const settingSSO = "auth.sso"

const (
	ssoPendingLife = 10 * time.Minute // 跳去 YesNAS 登录、再回来，最多等这么久
	ssoCacheFor    = 10 * time.Minute // 发行者的说明（discovery）、公钥缓存多久
	ssoNoPassword  = "!sso"           // 单点登录新建的账号没有密码（checkPassword 永远不对）
)

var (
	errSSOOff     = errors.New("单点登录还没有设置")
	errSSOExpired = errors.New("登录已经过期，请重新登录")
	errSSOBadName = errors.New("NAS 账号的用户名不能用作万象的名字（要 1 到 20 个字）")
)

// ssoConfig 是管理员填的：YesNAS 的发行者地址、客户端 ID、客户端密钥；Auto 是没登录时自动跳去登录
type ssoConfig struct {
	Issuer   string `json:"issuer"`
	ClientID string `json:"client_id"`
	Secret   string `json:"client_secret"`
	Auto     bool   `json:"auto"`
	// Host：装在 YesNAS 里时由 YesNAS 给的（见 SeedHostSSO）。Issuer 是 YesNAS 在本机的地址，
	// 浏览器走的是 YesNAS 自己的地址（万象挂在它下面）：去登录用相对路径，换令牌、拿公钥走本机，
	// 令牌里的发行者按浏览器打开的地址核对
	Host bool `json:"host,omitempty"`
}

func (c ssoConfig) enabled() bool { return c.Issuer != "" && c.ClientID != "" && c.Secret != "" }

// ssoPending 是跳去 YesNAS 登录的一次：回来时按 state 找到它
type ssoPending struct {
	nonce, verifier, redirect, next string
	issuer                          string // 令牌里应该是哪个发行者
	at                              time.Time
}

type discovery struct {
	Issuer   string `json:"issuer"`
	Authz    string `json:"authorization_endpoint"`
	Token    string `json:"token_endpoint"`
	JWKSURI  string `json:"jwks_uri"`
	jwks     map[string]*rsa.PublicKey
	jwksAt   time.Time
	loadedAt time.Time
}

// ssoLink 是等着输万象密码确认的绑定：YesNAS 的这个人和万象里同名的成员
type ssoLink struct {
	issuer, subject string
	user            uuid.UUID
	name, next      string
	at              time.Time
}

type ssoState struct {
	mu      sync.Mutex
	pending map[string]ssoPending
	links   map[string]ssoLink
	disco   map[string]*discovery // 按发行者地址
	client  *http.Client
}

func (s *Service) sso() *ssoState {
	s.ssoOnce.Do(func() {
		s.ssoSt = &ssoState{pending: map[string]ssoPending{}, links: map[string]ssoLink{}, disco: map[string]*discovery{}, client: &http.Client{Timeout: 10 * time.Second}}
	})
	return s.ssoSt
}

func (s *Service) loadSSO(ctx context.Context) (ssoConfig, error) {
	var c ssoConfig
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = $1`, settingSSO).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	return c, json.Unmarshal(raw, &c)
}

// ssoStatus 是 /api/auth/state 里给登录页的：开着没有、要不要自动跳
func (s *Service) ssoStatus(ctx context.Context) map[string]bool {
	c, err := s.loadSSO(ctx)
	if err != nil || !c.enabled() {
		return map[string]bool{"enabled": false, "auto": false}
	}
	return map[string]bool{"enabled": true, "auto": c.Auto}
}

func (s *Service) ssoRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/auth/sso", s.admin(s.getSSO))
	mux.HandleFunc("PUT /api/auth/sso", s.admin(s.putSSO))
	mux.HandleFunc("DELETE /api/auth/sso", s.admin(s.deleteSSO))
	mux.HandleFunc("GET /api/auth/sso/start", s.ssoStart)
	mux.HandleFunc("GET /api/auth/sso/callback", s.ssoCallback)
	mux.HandleFunc("POST /api/auth/sso/link", s.ssoLinkConfirm)
}

// callbackURL 是要填到 YesNAS 里的回调地址：按现在打开万象用的地址算
func callbackURL(r *http.Request) string {
	return site(r) + httpx.Prefix(r) + "/api/auth/sso/callback"
}

// site 是浏览器打开万象用的网站地址（挂在 YesNAS 下面时就是 YesNAS 的地址：它转过来时 Host 不变）
func site(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// getSSO：GET /api/auth/sso（管理员），{issuer, client_id, has_secret, auto, callback}，密钥不回给网页
func (s *Service) getSSO(w http.ResponseWriter, r *http.Request) {
	c, err := s.loadSSO(r.Context())
	if err != nil {
		httpx.InternalError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"issuer": c.Issuer, "client_id": c.ClientID, "has_secret": c.Secret != "", "auto": c.Auto,
		"enabled": c.enabled(), "callback": callbackURL(r),
	})
}

// putSSO：PUT /api/auth/sso（管理员），{issuer, client_id, client_secret, auto}；密钥空着是不改。
// 保存前去问一次发行者地址，连不上、不是 OpenID Connect 的不保存
func (s *Service) putSSO(w http.ResponseWriter, r *http.Request) {
	var req ssoConfig
	if !decode(w, r, &req) {
		return
	}
	old, err := s.loadSSO(r.Context())
	if err != nil {
		httpx.InternalError(w, err)
		return
	}
	req.Issuer = strings.TrimRight(strings.TrimSpace(req.Issuer), "/")
	req.ClientID = strings.TrimSpace(req.ClientID)
	req.Secret = strings.TrimSpace(req.Secret)
	if req.Secret == "" {
		req.Secret = old.Secret
	}
	req.Host = old.Host && strings.TrimRight(strings.TrimSpace(req.Issuer), "/") == old.Issuer
	if u, err := url.Parse(req.Issuer); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		httpx.Error(w, http.StatusBadRequest, "发行者地址要以 http:// 或 https:// 开头")
		return
	}
	if req.ClientID == "" || req.Secret == "" {
		httpx.Error(w, http.StatusBadRequest, "请填写客户端 ID 和客户端密钥")
		return
	}
	if _, err := s.provider(r.Context(), req, true); err != nil {
		httpx.Error(w, http.StatusBadRequest, "连不上这个发行者地址："+err.Error())
		return
	}
	raw, _ := json.Marshal(req)
	if _, err := s.db.ExecContext(r.Context(), `
		INSERT INTO settings (key, value, updated_by) VALUES ($1, $2, $3)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now(), updated_by = EXCLUDED.updated_by`,
		settingSSO, raw, UserFrom(r.Context()).ID); err != nil {
		httpx.InternalError(w, err)
		return
	}
	log.Printf("auth: single sign-on set to %s", req.Issuer)
	s.getSSO(w, r)
}

// deleteSSO：DELETE /api/auth/sso（管理员），关掉单点登录（已经对应好的账号留着，再开时接着用）
func (s *Service) deleteSSO(w http.ResponseWriter, r *http.Request) {
	if _, err := s.db.ExecContext(r.Context(), `DELETE FROM settings WHERE key = $1`, settingSSO); err != nil {
		httpx.InternalError(w, err)
		return
	}
	log.Printf("auth: single sign-on turned off")
	w.WriteHeader(http.StatusNoContent)
}

// safeNext 只接受本站的路径（/ 开头，不能是 //别的网站），免得登录完被带去别的网站。
// 经过反向代理挂在某个路径下时（见 httpx.Prefix），要在这个路径下面
func safeNext(r *http.Request, next string) string {
	prefix := httpx.Prefix(r)
	if !strings.HasPrefix(next, prefix+"/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") ||
		strings.HasPrefix(next, prefix+"/api/") {
		return prefix + "/"
	}
	return next
}

// ssoFail 回到网页，登录页显示原因（不再自动跳，免得来回跳个不停）
func ssoFail(w http.ResponseWriter, r *http.Request, err error) {
	log.Printf("auth: single sign-on failed: %v", err)
	http.Redirect(w, r, httpx.Prefix(r)+"/?sso_error="+url.QueryEscape(err.Error()), http.StatusFound)
}

func randomString(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// ssoStart：GET /api/auth/sso/start?next=/albums，跳去 YesNAS 登录（网页整页跳过来）
func (s *Service) ssoStart(w http.ResponseWriter, r *http.Request) {
	c, err := s.loadSSO(r.Context())
	if err == nil && !c.enabled() {
		err = errSSOOff
	}
	if err != nil {
		ssoFail(w, r, err)
		return
	}
	d, err := s.provider(r.Context(), c, false)
	if err != nil {
		ssoFail(w, r, fmt.Errorf("连不上 NAS：%w", err))
		return
	}
	st := s.sso()
	p := ssoPending{nonce: randomString(16), verifier: randomString(32), redirect: callbackURL(r),
		next: safeNext(r, r.URL.Query().Get("next")), issuer: c.Issuer, at: time.Now()}
	if c.Host {
		p.issuer = site(r)
	}
	state := randomString(16)
	st.mu.Lock()
	for k, v := range st.pending {
		if time.Since(v.at) > ssoPendingLife {
			delete(st.pending, k)
		}
	}
	if len(st.pending) > 10000 { // 被人刷这个接口：不再记新的
		st.mu.Unlock()
		ssoFail(w, r, errors.New("登录的人太多了，请稍后再试"))
		return
	}
	st.pending[state] = p
	st.mu.Unlock()

	sum := sha256.Sum256([]byte(p.verifier))
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {c.ClientID},
		"redirect_uri":          {p.redirect},
		"scope":                 {"openid profile"},
		"state":                 {state},
		"nonce":                 {p.nonce},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
	}
	sep := "?"
	if strings.Contains(d.Authz, "?") {
		sep = "&"
	}
	http.Redirect(w, r, d.Authz+sep+q.Encode(), http.StatusFound)
}

// ssoCallback：GET /api/auth/sso/callback?code=…&state=…，YesNAS 登录完跳回来：换身份、找到（或新建）成员、发登录 cookie
func (s *Service) ssoCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	st := s.sso()
	st.mu.Lock()
	p, ok := st.pending[q.Get("state")]
	delete(st.pending, q.Get("state")) // 只能用一次
	st.mu.Unlock()
	if !ok || time.Since(p.at) > ssoPendingLife {
		ssoFail(w, r, errSSOExpired)
		return
	}
	if e := q.Get("error"); e != "" {
		msg := q.Get("error_description")
		if msg == "" {
			msg = e
		}
		ssoFail(w, r, errors.New("NAS："+msg))
		return
	}
	c, err := s.loadSSO(r.Context())
	if err == nil && !c.enabled() {
		err = errSSOOff
	}
	if err != nil {
		ssoFail(w, r, err)
		return
	}
	claims, err := s.exchange(r.Context(), c, p, q.Get("code"))
	if err != nil {
		ssoFail(w, r, fmt.Errorf("NAS 的登录结果不对：%w", err))
		return
	}
	u, same, err := s.ssoUser(r.Context(), c.Issuer, claims)
	if err != nil {
		s.noteLogin(r.Context(), r, claims.Name, false)
		ssoFail(w, r, err)
		return
	}
	if same != nil {
		// 万象里有同名的成员：网页请他输一次那个账号的密码，对了才绑定（ssoLinkConfirm）
		ticket := randomString(24)
		st.mu.Lock()
		for k, v := range st.links {
			if time.Since(v.at) > ssoPendingLife {
				delete(st.links, k)
			}
		}
		st.links[ticket] = ssoLink{issuer: c.Issuer, subject: claims.Sub, user: same.ID, name: same.Name, next: p.next, at: time.Now()}
		st.mu.Unlock()
		http.Redirect(w, r, httpx.Prefix(r)+"/?"+url.Values{"sso_link": {ticket}, "sso_name": {same.Name}}.Encode(), http.StatusFound)
		return
	}
	s.ssoSignIn(w, r, u, p.next)
}

// ssoSignIn 开会话、发 cookie（记住 90 天，和勾了「记住登录状态」一样），回到原来要去的页面
func (s *Service) ssoSignIn(w http.ResponseWriter, r *http.Request, u *User, next string) {
	token, err := s.newSession(r.Context(), u.ID, sessionTTL)
	if err != nil {
		ssoFail(w, r, err)
		return
	}
	s.noteLogin(r.Context(), r, u.Name, true)
	s.issueCookie(w, r, token, true)
	http.Redirect(w, r, next, http.StatusFound)
}

// ssoLinkConfirm：POST /api/auth/sso/link，{"ticket", "password"}：输对同名账号的万象密码，绑定后登录，
// 回答 {"next": "/原来要去的页面"}。输错算在登录防猜密码的次数里（见 limit.go）
func (s *Service) ssoLinkConfirm(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Ticket   string `json:"ticket"`
		Password string `json:"password"`
	}
	if !decode(w, r, &req) {
		return
	}
	st := s.sso()
	st.mu.Lock()
	l, ok := st.links[req.Ticket]
	st.mu.Unlock()
	if !ok || time.Since(l.at) > ssoPendingLife {
		httpx.Error(w, http.StatusUnauthorized, errSSOExpired.Error())
		return
	}
	ips := clientIPs(r)
	if wait, blocked := logins.blocked(ips, l.name); blocked {
		httpx.Error(w, http.StatusTooManyRequests, waitMessage(wait))
		return
	}
	hashSlots <- struct{}{}
	good, err := s.CheckPassword(r.Context(), l.user, req.Password)
	<-hashSlots
	if err != nil {
		httpx.InternalError(w, err)
		return
	}
	if !good {
		logins.fail(ips, l.name)
		s.noteLogin(r.Context(), r, l.name, false)
		httpx.Error(w, http.StatusUnauthorized, "密码不对")
		return
	}
	st.mu.Lock()
	delete(st.links, req.Ticket)
	st.mu.Unlock()
	logins.succeed(ips, l.name)
	if _, err := s.db.ExecContext(r.Context(), `
		INSERT INTO user_sso (issuer, subject, user_id) VALUES ($1, $2, $3)
		ON CONFLICT (issuer, subject) DO UPDATE SET user_id = EXCLUDED.user_id`, l.issuer, l.subject, l.user); err != nil {
		httpx.InternalError(w, err)
		return
	}
	log.Printf("auth: single sign-on account linked to the member %q", l.name)
	token, err := s.newSession(r.Context(), l.user, sessionTTL)
	if err != nil {
		httpx.InternalError(w, err)
		return
	}
	s.noteLogin(r.Context(), r, l.name, true)
	s.issueCookie(w, r, token, true)
	httpx.JSON(w, http.StatusOK, map[string]string{"next": l.next})
}

// idClaims 是身份令牌里用到的几项
type idClaims struct {
	Iss      string          `json:"iss"`
	Sub      string          `json:"sub"`
	Aud      json.RawMessage `json:"aud"` // 一个字符串或者一串
	Exp      int64           `json:"exp"`
	Nonce    string          `json:"nonce"`
	Name     string          `json:"name"`
	Username string          `json:"preferred_username"`
	Role     string          `json:"role"`
}

func (c idClaims) audience(id string) bool {
	var one string
	if json.Unmarshal(c.Aud, &one) == nil {
		return one == id
	}
	var many []string
	if json.Unmarshal(c.Aud, &many) == nil {
		for _, a := range many {
			if a == id {
				return true
			}
		}
	}
	return false
}

// exchange 用一次性的码换身份令牌，验签、核对
func (s *Service) exchange(ctx context.Context, c ssoConfig, p ssoPending, code string) (*idClaims, error) {
	if code == "" {
		return nil, errors.New("no code")
	}
	d, err := s.provider(ctx, c, false)
	if err != nil {
		return nil, err
	}
	form := url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {p.redirect},
		"code_verifier": {p.verifier}, "client_id": {c.ClientID}, "client_secret": {c.Secret},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.Token, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := s.sso().client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var body struct {
		IDToken string `json:"id_token"`
		Error   string `json:"error"`
		Desc    string `json:"error_description"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&body); err != nil {
		return nil, fmt.Errorf("token endpoint returned %d", res.StatusCode)
	}
	if res.StatusCode != http.StatusOK || body.IDToken == "" {
		return nil, fmt.Errorf("token endpoint returned %d: %s %s", res.StatusCode, body.Error, body.Desc)
	}
	claims, err := s.verifyIDToken(ctx, d, body.IDToken)
	if err != nil {
		return nil, err
	}
	switch {
	case strings.TrimRight(claims.Iss, "/") != p.issuer:
		return nil, fmt.Errorf("issuer is %q, expected %q", claims.Iss, p.issuer)
	case !claims.audience(c.ClientID):
		return nil, errors.New("the token is for another app")
	case time.Now().After(time.Unix(claims.Exp, 0).Add(time.Minute)):
		return nil, errors.New("the token has expired")
	case claims.Nonce != p.nonce:
		return nil, errors.New("nonce mismatch")
	case claims.Sub == "":
		return nil, errors.New("no subject")
	}
	return claims, nil
}

// verifyIDToken 用发行者的公钥验 RS256 签名，返回里面的内容
func (s *Service) verifyIDToken(ctx context.Context, d *discovery, token string) (*idClaims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("malformed id_token")
	}
	var head struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || json.Unmarshal(raw, &head) != nil {
		return nil, errors.New("malformed id_token header")
	}
	if head.Alg != "RS256" {
		return nil, fmt.Errorf("unsupported signing algorithm %q", head.Alg)
	}
	key, err := s.publicKey(ctx, d, head.Kid)
	if err != nil {
		return nil, err
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, errors.New("malformed signature")
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], sig); err != nil {
		return nil, errors.New("bad signature")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("malformed payload")
	}
	var c idClaims
	if err := json.Unmarshal(payload, &c); err != nil {
		return nil, errors.New("malformed payload")
	}
	return &c, nil
}

// discover 读发行者的说明（/.well-known/openid-configuration），缓存一会儿；fresh 时不用缓存
func (s *Service) discover(ctx context.Context, issuer string, fresh bool) (*discovery, error) {
	st := s.sso()
	st.mu.Lock()
	d := st.disco[issuer]
	st.mu.Unlock()
	if d != nil && !fresh && time.Since(d.loadedAt) < ssoCacheFor {
		return d, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, issuer+"/.well-known/openid-configuration", nil)
	if err != nil {
		return nil, err
	}
	res, err := st.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s/.well-known/openid-configuration returned %d", issuer, res.StatusCode)
	}
	nd := &discovery{}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(nd); err != nil {
		return nil, errors.New("not an OpenID Connect provider")
	}
	if nd.Authz == "" || nd.Token == "" || nd.JWKSURI == "" {
		return nil, errors.New("not an OpenID Connect provider")
	}
	if strings.TrimRight(nd.Issuer, "/") != issuer {
		return nil, fmt.Errorf("it calls itself %q; use that address", nd.Issuer)
	}
	nd.loadedAt = time.Now()
	st.mu.Lock()
	st.disco[issuer] = nd
	st.mu.Unlock()
	return nd, nil
}

// provider 是这份配置的发行者说明：装在 YesNAS 里（Host）时不用去问，地址都是定的
func (s *Service) provider(ctx context.Context, c ssoConfig, fresh bool) (*discovery, error) {
	if !c.Host {
		return s.discover(ctx, c.Issuer, fresh)
	}
	st := s.sso()
	st.mu.Lock()
	defer st.mu.Unlock()
	key := "host " + c.Issuer
	d := st.disco[key]
	if d == nil {
		d = &discovery{Issuer: c.Issuer, Authz: "/oidc/authorize", Token: c.Issuer + "/oidc/token",
			JWKSURI: c.Issuer + "/oidc/jwks", loadedAt: time.Now()}
		st.disco[key] = d
	}
	return d, nil
}

// SeedHostSSO：装在 YesNAS 里、YesNAS 给了客户端 ID 和密钥时（WANMORY_SSO_CLIENT_ID、WANMORY_SSO_CLIENT_SECRET），
// 启动时把单点登录设好：第一次打开相册就是 YesNAS 里登录着的人，不用先建管理员。
// 管理员自己设的（不是 YesNAS 给的）不动；YesNAS 给的保留管理员改过的「自动登录」
func (s *Service) SeedHostSSO(ctx context.Context, hostURL, clientID, secret string) error {
	c := ssoConfig{Issuer: strings.TrimRight(hostURL, "/"), ClientID: clientID, Secret: secret, Auto: true, Host: true}
	old, err := s.loadSSO(ctx)
	if err != nil {
		return err
	}
	if old.enabled() && !old.Host {
		return nil
	}
	if old.Host {
		c.Auto = old.Auto
	}
	raw, _ := json.Marshal(c)
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO settings (key, value) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`, settingSSO, raw)
	return err
}

// publicKey 找签名用的公钥：缓存里没有这个 kid（对方换了密钥）时重新读一次
func (s *Service) publicKey(ctx context.Context, d *discovery, kid string) (*rsa.PublicKey, error) {
	st := s.sso()
	st.mu.Lock()
	keys, at := d.jwks, d.jwksAt
	st.mu.Unlock()
	pick := func(keys map[string]*rsa.PublicKey) *rsa.PublicKey {
		if k := keys[kid]; k != nil {
			return k
		}
		if kid == "" && len(keys) == 1 {
			for _, k := range keys {
				return k
			}
		}
		return nil
	}
	if k := pick(keys); k != nil && time.Since(at) < ssoCacheFor {
		return k, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.JWKSURI, nil)
	if err != nil {
		return nil, err
	}
	res, err := st.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var set struct {
		Keys []struct {
			Kty, Kid, N, E string
		} `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&set); err != nil {
		return nil, errors.New("cannot read the signing keys")
	}
	fresh := map[string]*rsa.PublicKey{}
	for _, k := range set.Keys {
		if k.Kty != "RSA" {
			continue
		}
		n, err1 := base64.RawURLEncoding.DecodeString(k.N)
		e, err2 := base64.RawURLEncoding.DecodeString(k.E)
		if err1 != nil || err2 != nil || len(e) > 4 {
			continue
		}
		fresh[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
	}
	st.mu.Lock()
	d.jwks, d.jwksAt = fresh, time.Now()
	st.mu.Unlock()
	if k := pick(fresh); k != nil {
		return k, nil
	}
	return nil, errors.New("unknown signing key")
}

// ssoUser 找到（或新建）YesNAS 这个人对应的成员：先按编号找；没对应过时，万象里有同名的返回 same（要输密码确认才绑定），
// 没有就新建一个
func (s *Service) ssoUser(ctx context.Context, issuer string, c *idClaims) (u, same *User, err error) {
	get := func(where string, arg any) (*User, error) {
		var u User
		err := s.db.QueryRowContext(ctx, `
			SELECT id, name, is_admin, avatar_id, avatar_style, created_at, locale FROM users WHERE `+where, arg).
			Scan(&u.ID, &u.Name, &u.IsAdmin, &u.Avatar, &u.AvatarStyle, &u.CreatedAt, &u.Locale)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return &u, err
	}
	var id uuid.UUID
	err = s.db.QueryRowContext(ctx, `SELECT user_id FROM user_sso WHERE issuer = $1 AND subject = $2`, issuer, c.Sub).Scan(&id)
	if err == nil {
		if u, err := get("id = $1", id); u != nil || err != nil {
			return u, nil, err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, err
	}

	name := strings.TrimSpace(c.Username)
	if name == "" {
		name = strings.TrimSpace(c.Name)
	}
	if n := utf8.RuneCountInString(name); n == 0 || n > maxName {
		return nil, nil, errSSOBadName
	}
	admin := c.Role == "admin"
	for range 2 { // 同时有两个请求在建同名账号时，第二次按名字找到
		existing, err := get("lower(name) = lower($1)", name)
		if err != nil {
			return nil, nil, err
		}
		if existing != nil {
			return nil, existing, nil
		}
		nu := &User{Name: name, IsAdmin: admin}
		err = s.db.QueryRowContext(ctx, `
			INSERT INTO users (name, password_hash, is_admin) VALUES ($1, $2, $3) RETURNING id, created_at`,
			name, ssoNoPassword, admin).Scan(&nu.ID, &nu.CreatedAt)
		if err != nil && strings.Contains(err.Error(), "users_name_idx") {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		if _, err := s.db.ExecContext(ctx, `INSERT INTO user_sso (issuer, subject, user_id) VALUES ($1, $2, $3)
			ON CONFLICT (issuer, subject) DO UPDATE SET user_id = EXCLUDED.user_id`, issuer, c.Sub, nu.ID); err != nil {
			return nil, nil, err
		}
		log.Printf("auth: created member %q from single sign-on (admin: %v)", name, admin)
		return nu, nil, nil
	}
	return nil, nil, ErrNameTaken
}
