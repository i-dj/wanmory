package assets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

// 放在 YesNAS 里时，谁能读、能写哪个文件夹由 YesNAS 说了算（和「文件」里的权限一致）。
// 相册容器以 root 读文件，所以每次都要先问 YesNAS；约定见 photos-sources-check.md

// HostAccess 是 YesNAS 对「这个人对这个路径」的回答
type HostAccess struct {
	Read  bool     `json:"read"`
	Write bool     `json:"write"`
	Path  string   `json:"path"`  // 解析了符号链接的真实路径（宿主机上的）
	Skip  []string `json:"skip"`  // 里面「文件」里看不到的目录，扫描时必须跳过（宿主机上的路径）
	Fixed string   `json:"fixed"` // 这个文件夹不能搬走的原因（整个存储、共享文件夹……），能搬时是空的
}

// ErrHostOffline 是 YesNAS 说找不到这个路径：盘没挂上也是这样，不能当成照片被删了
var ErrHostOffline = errors.New("找不到这个文件夹（盘没有挂上，或者文件夹被移走、改名了）")

// HostChecker 向 YesNAS 问：user（YesNAS 账号名）对 hostPath 有什么权限
type HostChecker func(ctx context.Context, user, hostPath string) (*HostAccess, error)

// Mount 是宿主机路径到容器路径的对应，比如 /mnt → /host/mnt
type Mount struct{ Host, Container string }

// ParseMounts 读 "/mnt:/host/mnt,/other:/host/other"
func ParseMounts(s string) ([]Mount, error) {
	var out []Mount
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		h, c, ok := strings.Cut(part, ":")
		if !ok || !filepath.IsAbs(h) || !filepath.IsAbs(c) {
			return nil, fmt.Errorf("挂载对应写法不对：%q（应为 /宿主机路径:/容器路径）", part)
		}
		out = append(out, Mount{Host: filepath.Clean(h), Container: filepath.Clean(c)})
	}
	return out, nil
}

// toContainer 把宿主机路径换成容器里的路径；不在任何一个挂载里就不行
func toContainer(mounts []Mount, host string) (string, bool) {
	host = filepath.Clean(host)
	for _, m := range mounts {
		if within(m.Host, host) {
			return filepath.Join(m.Container, strings.TrimPrefix(host, m.Host)), true
		}
	}
	return "", false
}

// toHost 把容器里的路径换回宿主机上的；不在挂载里的原样返回
func toHost(mounts []Mount, path string) string {
	path = filepath.Clean(path)
	for _, m := range mounts {
		if within(m.Container, path) {
			return filepath.Join(m.Host, strings.TrimPrefix(path, m.Container))
		}
	}
	return path
}

// NewYesNASChecker 是向本机 YesNAS 问权限的 HostChecker。base 必须是 http://127.0.0.1:端口（YesNAS 只认本机直连）
func NewYesNASChecker(base, token string) HostChecker {
	client := &http.Client{Timeout: 10 * time.Second}
	return func(ctx context.Context, user, hostPath string) (*HostAccess, error) {
		body, _ := json.Marshal(map[string]string{"path": hostPath})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/webapps/photos/sources/check", bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Import-Token", token)
		req.Header.Set("X-On-Behalf-Of", user)
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("连不上 YesNAS：%w", err)
		}
		defer resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusNotFound:
			return nil, ErrHostOffline
		case resp.StatusCode == http.StatusUnauthorized:
			return nil, errors.New("YesNAS 不认这个账号或令牌（请在 YesNAS 里打开一次这个应用）")
		case resp.StatusCode != http.StatusOK:
			return nil, fmt.Errorf("YesNAS 回答了 %d", resp.StatusCode)
		}
		var a HostAccess
		if err := json.NewDecoder(resp.Body).Decode(&a); err != nil {
			return nil, err
		}
		return &a, nil
	}
}

// HostHome 是 YesNAS 给某个成员的「照片」文件夹：在「我的文件」下面，没有时 YesNAS 会建。
// 相册以 root 写文件，写完要把属主改成 UID/GID，成员才能在「文件」和 SMB 里改、删自己的照片
type HostHome struct {
	Path string `json:"path"` // 宿主机上的真实路径
	UID  int    `json:"uid"`
	GID  int    `json:"gid"`
}

// HomeFinder 向 YesNAS 问：user（YesNAS 账号名）的照片文件夹在哪。找不到（没有个人文件夹、盘没挂上）时返回 ErrHostOffline
type HomeFinder func(ctx context.Context, user string) (*HostHome, error)

// NewYesNASHome 是向本机 YesNAS 问照片文件夹的 HomeFinder，约定见 photos-home-folder.md
func NewYesNASHome(base, token string) HomeFinder {
	client := &http.Client{Timeout: 10 * time.Second}
	return func(ctx context.Context, user string) (*HostHome, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/webapps/photos/home", strings.NewReader("{}"))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Import-Token", token)
		req.Header.Set("X-On-Behalf-Of", user)
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("连不上 YesNAS：%w", err)
		}
		defer resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusNotFound:
			return nil, ErrHostOffline
		case resp.StatusCode == http.StatusUnauthorized:
			return nil, errors.New("YesNAS 不认这个账号或令牌（请在 YesNAS 里打开一次这个应用）")
		case resp.StatusCode != http.StatusOK:
			return nil, fmt.Errorf("YesNAS 回答了 %d", resp.StatusCode)
		}
		var h HostHome
		if err := json.NewDecoder(resp.Body).Decode(&h); err != nil {
			return nil, err
		}
		if !filepath.IsAbs(h.Path) {
			return nil, errors.New("YesNAS 给的照片文件夹路径不对")
		}
		return &h, nil
	}
}
