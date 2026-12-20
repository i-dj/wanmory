package auth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakeIdP 是一个最小的 OpenID Connect 服务器（像 YesNAS）：发现地址、公钥、换令牌
type fakeIdP struct {
	srv    *httptest.Server
	key    *rsa.PrivateKey
	claims map[string]any // 下一次换令牌时签进去的内容
	form   map[string]string
}

func newFakeIdP(t *testing.T) *fakeIdP {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIdP{key: key}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer": f.srv.URL, "authorization_endpoint": f.srv.URL + "/oidc/authorize",
			"token_endpoint": f.srv.URL + "/oidc/token", "jwks_uri": f.srv.URL + "/oidc/jwks",
		})
	})
	mux.HandleFunc("GET /oidc/jwks", func(w http.ResponseWriter, r *http.Request) {
		b64 := base64.RawURLEncoding
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "kid": "k1", "alg": "RS256",
			"n": b64.EncodeToString(key.N.Bytes()), "e": b64.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	})
	mux.HandleFunc("POST /oidc/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.form = map[string]string{}
		for k := range r.PostForm {
			f.form[k] = r.PostForm.Get(k)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"id_token": f.sign(f.claims), "access_token": "x"})
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeIdP) sign(claims map[string]any) string {
	b64 := base64.RawURLEncoding
	head, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": "k1"})
	body, _ := json.Marshal(claims)
	text := b64.EncodeToString(head) + "." + b64.EncodeToString(body)
	sum := sha256.Sum256([]byte(text))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, sum[:])
	return text + "." + b64.EncodeToString(sig)
}

func TestSSOExchange(t *testing.T) {
	idp := newFakeIdP(t)
	s := &Service{}
	c := ssoConfig{Issuer: idp.srv.URL, ClientID: "wanmory", Secret: "s3cret"}
	p := ssoPending{nonce: "n1", verifier: "v1", redirect: "http://photos/api/auth/sso/callback", issuer: idp.srv.URL}
	good := func() map[string]any {
		return map[string]any{"iss": idp.srv.URL, "aud": "wanmory", "sub": "7", "exp": time.Now().Add(time.Hour).Unix(),
			"nonce": "n1", "preferred_username": "小明", "role": "admin"}
	}

	idp.claims = good()
	got, err := s.exchange(context.Background(), c, p, "code1")
	if err != nil || got.Sub != "7" || got.Username != "小明" || got.Role != "admin" {
		t.Fatalf("正常的登录结果没通过：%+v %v", got, err)
	}
	if idp.form["code_verifier"] != "v1" || idp.form["client_secret"] != "s3cret" || idp.form["redirect_uri"] != p.redirect {
		t.Fatalf("换令牌时带的参数不对：%v", idp.form)
	}

	bad := map[string]func(map[string]any){
		"别的发行者":    func(m map[string]any) { m["iss"] = "http://evil" },
		"给别的应用的":   func(m map[string]any) { m["aud"] = "other" },
		"过期了":      func(m map[string]any) { m["exp"] = time.Now().Add(-time.Hour).Unix() },
		"nonce 不对": func(m map[string]any) { m["nonce"] = "n2" },
		"没有 sub":   func(m map[string]any) { delete(m, "sub") },
	}
	for name, edit := range bad {
		m := good()
		edit(m)
		idp.claims = m
		if _, err := s.exchange(context.Background(), c, p, "code1"); err == nil {
			t.Errorf("%s 的令牌不该通过", name)
		}
	}

	// aud 是一串的也认
	m := good()
	m["aud"] = []string{"x", "wanmory"}
	idp.claims = m
	if _, err := s.exchange(context.Background(), c, p, "code1"); err != nil {
		t.Errorf("aud 是数组时应该通过：%v", err)
	}

	// 签名被改过
	idp.claims = good()
	d, _ := s.discover(context.Background(), c.Issuer, false)
	tok := idp.sign(good())
	parts := strings.Split(tok, ".")
	forged, _ := json.Marshal(map[string]any{"iss": idp.srv.URL, "aud": "wanmory", "sub": "1", "exp": time.Now().Add(time.Hour).Unix(), "nonce": "n1"})
	if _, err := s.verifyIDToken(context.Background(), d, parts[0]+"."+base64.RawURLEncoding.EncodeToString(forged)+"."+parts[2]); err == nil {
		t.Error("改过内容的令牌不该通过验签")
	}
}

// 装在 YesNAS 里（Host）：不去问发行者说明，去登录用相对路径；令牌按本机换，发行者按浏览器打开的地址核对
func TestSSOHost(t *testing.T) {
	idp := newFakeIdP(t)
	s := &Service{}
	c := ssoConfig{Issuer: idp.srv.URL, ClientID: "wanmory", Secret: "s3cret", Host: true}
	d, err := s.provider(context.Background(), c, true)
	if err != nil || d.Authz != "/oidc/authorize" || d.Token != idp.srv.URL+"/oidc/token" {
		t.Fatalf("发行者说明不对：%+v %v", d, err)
	}
	p := ssoPending{nonce: "n1", verifier: "v1", redirect: "http://nas.local/apps/photos/api/auth/sso/callback", issuer: "http://nas.local"}
	claims := func(iss string) map[string]any {
		return map[string]any{"iss": iss, "aud": "wanmory", "sub": "7", "exp": time.Now().Add(time.Hour).Unix(),
			"nonce": "n1", "preferred_username": "小明", "role": "admin"}
	}
	idp.claims = claims("http://nas.local")
	if got, err := s.exchange(context.Background(), c, p, "code1"); err != nil || got.Sub != "7" {
		t.Fatalf("浏览器地址签发的令牌应该通过：%+v %v", got, err)
	}
	idp.claims = claims("http://other.local")
	if _, err := s.exchange(context.Background(), c, p, "code1"); err == nil {
		t.Error("别的地址签发的令牌不该通过")
	}

	r := httptest.NewRequest("GET", "/api/auth/sso/start", nil)
	r.Host = "nas.local:8443"
	r.Header.Set("X-Forwarded-Proto", "https")
	r.Header.Set("X-Forwarded-Prefix", "/apps/photos")
	if got := callbackURL(r); got != "https://nas.local:8443/apps/photos/api/auth/sso/callback" {
		t.Errorf("回调地址是 %s", got)
	}
}

func TestSSODiscoverIssuerMismatch(t *testing.T) {
	idp := newFakeIdP(t)
	s := &Service{}
	// 用别的地址（多了路径）访问：对方自称的发行者对不上，不保存
	if _, err := s.discover(context.Background(), idp.srv.URL+"/x", true); err == nil {
		t.Fatal("发行者地址对不上时应该报错")
	}
}

func TestSafeNext(t *testing.T) {
	plain := httptest.NewRequest("GET", "/api/auth/sso/start", nil)
	for in, want := range map[string]string{
		"/albums?x=1": "/albums?x=1", "": "/", "https://evil.com": "/", "//evil.com": "/", "/\\evil.com": "/", "/api/auth/logout": "/",
	} {
		if got := safeNext(plain, in); got != want {
			t.Errorf("safeNext(%q) = %q，应该是 %q", in, got, want)
		}
	}
	// 经过 YesNAS 的反向代理挂在 /apps/photos 下：只能回到这个路径下面
	proxied := httptest.NewRequest("GET", "/api/auth/sso/start", nil)
	proxied.Header.Set("X-Forwarded-Prefix", "/apps/photos")
	for in, want := range map[string]string{
		"/apps/photos/albums": "/apps/photos/albums", "/albums": "/apps/photos/", "": "/apps/photos/",
		"/apps/photos/api/auth/logout": "/apps/photos/", "//evil.com": "/apps/photos/",
	} {
		if got := safeNext(proxied, in); got != want {
			t.Errorf("代理后 safeNext(%q) = %q，应该是 %q", in, got, want)
		}
	}
}
