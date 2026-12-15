package assets

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/wanmory/wanmory/server/internal/auth"
	"github.com/wanmory/wanmory/server/internal/httpx"
)

// 内嵌进 YesNAS 时，YesNAS 的 ⌘K 搜索框也来这里搜（经过它的反向代理，带着这个人在万象的登录状态，只搜得到他看得到的）：
// GET /api/search/brief?q=海边，回答一组组结果，格式是 YesNAS 定的、和万象无关的通用样子：
//
//	{"groups": [{"kind": "photos", "tile": true, "total": 214, "more": "/search/q=…", "items": [{"id", "thumb", "path"}]},
//	            {"kind": "albums", "items": [{"id", "title", "count", "thumb", "path"}]}]}
//
// thumb、path、more 都是万象自己的地址（不带前缀），YesNAS 自己加上 /apps/<id>。照片按意思搜（要 AI 服务），
// AI 服务没开时照片这一组没有，相册按名字照样搜

const briefPhotos = 12 // 照片最多给几张（YesNAS 里一行方块）

const briefAlbums = 5

type briefItem struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
	Count int    `json:"count,omitempty"`
	Thumb string `json:"thumb,omitempty"`
	Path  string `json:"path"`
}

type briefGroup struct {
	Kind  string      `json:"kind"`
	Tile  bool        `json:"tile,omitempty"`
	Total int         `json:"total,omitempty"`
	More  string      `json:"more,omitempty"`
	Items []briefItem `json:"items"`
}

func (s *Service) brief(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" || len([]rune(q)) > 100 {
		httpx.JSON(w, http.StatusOK, map[string]any{"groups": []briefGroup{}})
		return
	}
	user := auth.UserID(r.Context())
	groups := []briefGroup{}
	photos, err := s.briefPhotos(r.Context(), q, user)
	if err != nil && !errors.Is(err, ErrSearchUnavailable) && !errors.Is(err, ErrSearchNeedsModels) {
		httpx.InternalError(w, err)
		return
	}
	if photos != nil {
		groups = append(groups, *photos)
	}
	albums, err := s.store.briefAlbums(r.Context(), q, user)
	if err != nil {
		httpx.InternalError(w, err)
		return
	}
	if len(albums) > 0 {
		groups = append(groups, briefGroup{Kind: "albums", Items: albums})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"groups": groups})
}

// briefPhotos 按意思搜到的前几张照片和一共多少张；一张都没有时是 nil
func (s *Service) briefPhotos(ctx context.Context, q string, user uuid.UUID) (*briefGroup, error) {
	f := Filter{Query: q, User: user}
	list, _, err := s.store.Page(ctx, f, nil, briefPhotos)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	sum, err := s.store.Summary(ctx, f)
	if err != nil {
		return nil, err
	}
	more := "/search/" + url.Values{"q": {q}}.Encode()
	g := briefGroup{Kind: "photos", Tile: true, Total: sum.Photos + sum.Videos, More: more}
	for _, a := range list {
		g.Items = append(g.Items, briefItem{ID: a.ID.String(), Title: a.FileName, Thumb: "/api/assets/" + a.ID.String() + "/thumbnail", Path: more})
	}
	return &g, nil
}

// briefAlbums 名字里有 q 的相册（这个人看得到的），照片多的在前
func (s *Store) briefAlbums(ctx context.Context, q string, user uuid.UUID) ([]briefItem, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT al.id, al.name, al.cover_id,
		       (SELECT count(*) FROM album_assets x JOIN assets a ON a.id = x.asset_id
		         WHERE x.album_id = al.id AND a.deleted_at IS NULL AND NOT a.hidden) AS n
		FROM albums al
		WHERE `+albumVisible("$2")+` AND al.name ILIKE '%' || $1 || '%'
		ORDER BY n DESC, al.name LIMIT $3`, likeEscape(q), user, briefAlbums)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []briefItem
	for rows.Next() {
		var (
			id    uuid.UUID
			name  string
			cover *uuid.UUID
			n     int
		)
		if err := rows.Scan(&id, &name, &cover, &n); err != nil {
			return nil, err
		}
		it := briefItem{ID: id.String(), Title: name, Count: n, Path: "/album/" + id.String()}
		if cover != nil {
			it.Thumb = "/api/assets/" + cover.String() + "/thumbnail"
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// likeEscape 让 % 和 _ 按字面匹配（ILIKE 里它们是通配符）
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
