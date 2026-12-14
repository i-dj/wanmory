package assets

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// 上传的照片按拍摄年月放：upload/2025/2025-06/IMG_0001.jpg。拍摄时间按照片自己的时区算月份。
// 找不到拍摄时间的放 upload/undated/2026-11/（上传的年月），一次导入的一批在一起，好找。
// 刚传上来时还不知道拍摄时间，先放 upload/incoming/，metadata 任务读完信息再挪过去。
// 之后在网页上改拍摄时间只改数据库，不挪文件。网页上传和手机同步放在一起，不按来源分。
// 以前按上传时间放（upload/2026/11/）的，用 wanmory organize-uploads 一次性挪过来。

const (
	incomingDir = "incoming"
	undatedDir  = "undated"
)

// uploadFolder 是照片该放的文件夹（相对上传目录）。offset 是照片自己的时区（"+08:00"），没有按服务器时区
func uploadFolder(taken *time.Time, offset *string, uploaded time.Time) string {
	if clock := localClock(taken, offset); clock != nil {
		return filepath.Join((*clock)[:4], (*clock)[:7])
	}
	return filepath.Join(undatedDir, uploaded.In(time.Local).Format("2006-01"))
}

// fileIncoming 把还在 incoming/ 里的照片挪到它该放的文件夹；不在 incoming/ 里的不动
func (s *Service) fileIncoming(ctx context.Context, a *Asset, taken *time.Time, offset *string) error {
	uploadDir, err := s.uploadDir(ctx)
	if err != nil {
		return err
	}
	if filepath.Dir(a.OriginalPath) != filepath.Join(uploadDir, incomingDir) {
		return nil
	}
	_, err = moveAssetFile(ctx, s.db, a.ID, a.OriginalPath, filepath.Join(uploadDir, uploadFolder(taken, offset, a.CreatedAt)))
	return err
}

// moveAssetFile 把照片文件从 from 挪进 dir（重名时加 -1、-2，不会覆盖），同时改数据库里的路径，返回新路径。
// 先在新位置建硬链接、改路径，最后删旧名字，任何时候数据库里的路径都打得开。
// 数据库里的路径已经不是 from（别的地方挪过、删了）时什么都不做，返回 errMoved
func moveAssetFile(ctx context.Context, db *sql.DB, id uuid.UUID, from, dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	dest, err := placeUnique(from, dir, filepath.Base(from))
	if err != nil {
		return "", err
	}
	res, err := db.ExecContext(ctx, `UPDATE assets SET original_path = $3 WHERE id = $1 AND original_path = $2`, id, from, dest)
	if err != nil {
		os.Remove(dest)
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		os.Remove(dest)
		return "", errMoved
	}
	if err := os.Remove(from); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return dest, fmt.Errorf("moved to %s but cannot remove the old name: %w", dest, err)
	}
	return dest, nil
}

var errMoved = errors.New("the photo's path changed meanwhile")

// UploadMove 是整理上传目录时要挪的一个文件
type UploadMove struct {
	ID      uuid.UUID
	From    string
	Dir     string     // 挪进的文件夹
	Guessed *time.Time // 按文件名猜出来的拍摄时间（以前没有拍摄时间的），挪的时候一起写进数据库
	Deleted bool       // 在最近删除里
}

// OrphanFile 是上传目录里数据库没有记录的文件
type OrphanFile struct {
	Path      string
	Size      int64
	Duplicate *uuid.UUID // 内容和这张照片完全一样（最近删除里的也算），nil 是图库里没有
}

// PlanUploadMoves 列出上传目录里不在该放的文件夹的照片（最近删除里的也算），不动任何东西。
// 没有拍摄时间、也没手动改过的，按文件名猜一个，用它决定文件夹
func PlanUploadMoves(ctx context.Context, db *sql.DB, uploadDir string) ([]UploadMove, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, original_path, taken_at, COALESCE(taken_offset, exif->>'OffsetTimeOriginal', exif->>'OffsetTime'),
		       created_at, file_mtime, 'taken_at' = ANY(edited) OR 'taken_at' = ANY(guessed), deleted_at IS NOT NULL
		FROM assets WHERE starts_with(original_path, $1)
		ORDER BY original_path`, uploadDir+string(filepath.Separator))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	incoming := filepath.Join(uploadDir, incomingDir)
	var moves []UploadMove
	for rows.Next() {
		var m UploadMove
		var taken *time.Time
		var offset *string
		var created, mtime time.Time
		var touched bool
		if err := rows.Scan(&m.ID, &m.From, &taken, &offset, &created, &mtime, &touched, &m.Deleted); err != nil {
			return nil, err
		}
		if filepath.Dir(m.From) == incoming { // 刚传上来、还在等读信息的，由服务自己挪
			continue
		}
		if taken == nil && !touched {
			if t, _, ok := guessFromFileName(m.From, mtime, created); ok {
				taken, m.Guessed = &t, &t
			}
		}
		m.Dir = filepath.Join(uploadDir, uploadFolder(taken, offset, created))
		if filepath.Dir(m.From) == m.Dir && m.Guessed == nil {
			continue
		}
		moves = append(moves, m)
	}
	return moves, rows.Err()
}

// ApplyUploadMoves 按计划挪文件，每挪一个往 undo 里写一行「id、原路径、新路径」，用 UndoUploadMoves 能挪回去。
// 猜出来的拍摄时间同时写进数据库（记在 guessed 里，信息栏里能还原）。progress 每挪 500 个调用一次。
// 挪完删掉上传目录里空了的文件夹。返回挪了几个和没挪成的
func ApplyUploadMoves(ctx context.Context, db *sql.DB, uploadDir string, moves []UploadMove, undo *bufio.Writer, progress func(done int)) (int, []string, error) {
	done := 0
	var failed []string
	for i, m := range moves {
		if err := ctx.Err(); err != nil {
			return done, failed, err
		}
		if m.Guessed != nil {
			if _, err := db.ExecContext(ctx, `
				UPDATE assets SET taken_at = $2, guessed = array_append(array_remove(guessed, 'taken_at'), 'taken_at'), updated_at = now()
				WHERE id = $1 AND taken_at IS NULL AND NOT 'taken_at' = ANY(edited)`, m.ID, *m.Guessed); err != nil {
				return done, failed, err
			}
		}
		if filepath.Dir(m.From) != m.Dir {
			dest, err := moveAssetFile(ctx, db, m.ID, m.From, m.Dir)
			if dest != "" {
				fmt.Fprintf(undo, "%s\t%s\t%s\n", m.ID, m.From, dest)
				if err := undo.Flush(); err != nil {
					return done, failed, err
				}
			}
			if err != nil {
				failed = append(failed, fmt.Sprintf("%s: %v", m.From, err))
				if dest == "" {
					continue
				}
			}
		}
		done++
		if progress != nil && (i+1)%500 == 0 {
			progress(i + 1)
		}
	}
	removeEmptyDirs(uploadDir)
	return done, failed, nil
}

// UndoUploadMoves 按 ApplyUploadMoves 写的记录把文件挪回原来的路径（倒着来）。猜出来的拍摄时间不改回去，信息栏里能还原
func UndoUploadMoves(ctx context.Context, db *sql.DB, uploadDir, logPath string) (int, []string, error) {
	data, err := os.ReadFile(logPath)
	if err != nil {
		return 0, nil, err
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	slices.Reverse(lines)
	done := 0
	var failed []string
	for _, line := range lines {
		f := strings.Split(line, "\t")
		if len(f) != 3 {
			continue
		}
		id, err := uuid.Parse(f[0])
		if err != nil {
			continue
		}
		from, to := f[1], f[2]
		if err := os.MkdirAll(filepath.Dir(from), 0o755); err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", from, err))
			continue
		}
		if err := os.Link(to, from); err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", from, err))
			continue
		}
		res, err := db.ExecContext(ctx, `UPDATE assets SET original_path = $2 WHERE id = $1 AND original_path = $3`, id, from, to)
		if n, _ := res.RowsAffected(); err != nil || n == 0 {
			os.Remove(from)
			failed = append(failed, fmt.Sprintf("%s: the photo's path changed meanwhile", from))
			continue
		}
		os.Remove(to)
		done++
	}
	removeEmptyDirs(uploadDir)
	return done, failed, nil
}

// FindOrphans 列出上传目录里数据库没有记录的文件（.tmp、incoming 和隐藏文件夹不算），算校验值看图库里有没有一样的
func FindOrphans(ctx context.Context, db *sql.DB, uploadDir string) ([]OrphanFile, error) {
	known := map[string]bool{}
	rows, err := db.QueryContext(ctx, `SELECT original_path FROM assets WHERE starts_with(original_path, $1)`, uploadDir+string(filepath.Separator))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			rows.Close()
			return nil, err
		}
		known[p] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var out []OrphanFile
	err = filepath.WalkDir(uploadDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != uploadDir && (strings.HasPrefix(d.Name(), ".") || path == filepath.Join(uploadDir, incomingDir)) {
				return filepath.SkipDir
			}
			return nil
		}
		if known[path] || strings.HasPrefix(d.Name(), ".") || !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		o := OrphanFile{Path: path, Size: info.Size()}
		sum, err := sha1File(path)
		if err != nil {
			return err
		}
		var id uuid.UUID
		switch err := db.QueryRowContext(ctx, `SELECT id FROM assets WHERE checksum = $1 LIMIT 1`, sum).Scan(&id); {
		case err == nil:
			o.Duplicate = &id
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		out = append(out, o)
		return ctx.Err()
	})
	return out, err
}

// removeEmptyDirs 删掉上传目录里空了的文件夹（从里往外），上传目录本身、隐藏文件夹和 incoming 不删
func removeEmptyDirs(root string) {
	var dirs []string
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() || path == root {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || path == filepath.Join(root, incomingDir) {
			return filepath.SkipDir
		}
		dirs = append(dirs, path)
		return nil
	})
	slices.Reverse(dirs)
	for _, d := range dirs {
		os.Remove(d) // 不是空的会失败，正好
	}
}
