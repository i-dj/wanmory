package assets

import (
	"context"
	"encoding/base64"
	"log"
	"os"
	"time"

	"github.com/google/uuid"
)

const blurSize = 20 // 占位小图的长边，像素：放大模糊后看得出颜色和轮廓就够，一张一两百字节

// makeBlur 把缩略图再缩成 20 像素的 WebP，返回 base64；做不出来返回空字符串（网页上就还是灰底，不影响别的）
func makeBlur(ctx context.Context, thumb string) string {
	f, err := os.CreateTemp("", "wanmory-blur-*.webp")
	if err != nil {
		log.Printf("assets: cannot make the blurred placeholder: %v", err)
		return ""
	}
	f.Close()
	defer os.Remove(f.Name())
	if err := vipsThumbnail(ctx, thumb, f.Name(), blurSize, "Q=40,strip"); err != nil {
		log.Printf("assets: cannot make the blurred placeholder: %s", oneLine(err))
		return ""
	}
	b, err := os.ReadFile(f.Name())
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(b)
}

// BackfillBlur 给以前传的、还没有占位小图的照片补上，从新到旧一张张做（每张几十毫秒），启动时在后台跑一遍。
// 不动 updated_at：照片本身没变
func (s *Service) BackfillBlur(ctx context.Context) {
	done := 0
	for ctx.Err() == nil {
		n, err := s.backfillBlurs(ctx, 200)
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("assets: adding blurred placeholders stopped: %v", err)
			}
			return
		}
		if n == 0 {
			break
		}
		done += n
	}
	if done > 0 {
		log.Printf("assets: added blurred placeholders to %d existing photos", done)
	}
}

func (s *Service) backfillBlurs(ctx context.Context, limit int) (int, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, thumbnail_path FROM assets WHERE blur IS NULL AND thumbnail_path IS NOT NULL
		ORDER BY created_at DESC LIMIT $1`, limit)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	type item struct {
		id    uuid.UUID
		thumb string
	}
	var list []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.thumb); err != nil {
			return 0, err
		}
		list = append(list, it)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, it := range list {
		one, cancel := context.WithTimeout(ctx, 30*time.Second)
		blur := makeBlur(one, it.thumb)
		cancel()
		if ctx.Err() != nil {
			return 0, ctx.Err() // 正在关：没做成的留着下次启动再做，不记成做不出来
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE assets SET blur = $2 WHERE id = $1`, it.id, blur); err != nil {
			return 0, err
		}
	}
	return len(list), nil
}

// coverBlurs 给相册的封面填上占位小图
func (s *Store) coverBlurs(ctx context.Context, albums []Album) error {
	var ids []uuid.UUID
	for _, a := range albums {
		if a.Cover != nil {
			ids = append(ids, *a.Cover)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, blur FROM assets WHERE id = ANY($1::uuid[]) AND blur <> ''`, uuidStrings(ids))
	if err != nil {
		return err
	}
	defer rows.Close()
	blurs := map[uuid.UUID]string{}
	for rows.Next() {
		var id uuid.UUID
		var blur string
		if err := rows.Scan(&id, &blur); err != nil {
			return err
		}
		blurs[id] = blur
	}
	for i := range albums {
		if a := &albums[i]; a.Cover != nil {
			a.CoverBlur = blurs[*a.Cover]
		}
	}
	return rows.Err()
}
