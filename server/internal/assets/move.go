package assets

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/wanmory/wanmory/server/internal/auth"
	"github.com/wanmory/wanmory/server/internal/httpx"
)

// 移动位置：把一个照片来源的文件夹（包括里面不是照片的文件）整个搬到别的位置，在后台一个文件一个文件地搬。
// 一开始就把来源的位置改成新的，之后上传的照片直接存到新位置；老位置记在 move_from，搬空了才清掉。
// 每个文件都是先在新位置放好、改数据库里的路径、最后删老的，所以任何时候每张照片都打得开，
// 相册重启、盘掉线后接着搬就行，不会丢也不会搬两份。搬的过程中不扫描这个来源，搬完再扫。

// SourceMove 是正在进行的移动
type SourceMove struct {
	From       string `json:"from"` // 老位置（宿主机上的路径）
	Files      int64  `json:"files"`
	FilesTotal int64  `json:"files_total"` // 0 是还没数完
	Bytes      int64  `json:"bytes"`
	BytesTotal int64  `json:"bytes_total"`
	Paused     bool   `json:"paused"`
	Error      string `json:"error"` // 停下来的原因，空的是用户自己暂停的

	from string // 容器里的路径
}

const moveRetry = time.Minute

var (
	errMoveStopped = errors.New("stopped")
	errMoveNoSpace = errors.New("新位置没有空间了")
	errMoveAway    = errors.New("找不到文件夹，可能是硬盘没有挂上")
)

// RunMoves 搬所有要搬的来源，一次一个；相册重启后接着搬
func (s *Service) RunMoves(ctx context.Context) {
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-s.moveKick:
		}
		list, err := s.store.movingSources(ctx)
		if err != nil {
			log.Printf("sources: listing moves failed: %v", err)
		}
		for _, src := range list {
			s.runMove(ctx, src)
		}
		timer.Reset(moveRetry)
	}
}

func (s *Service) kickMoves() {
	select {
	case s.moveKick <- struct{}{}:
	default:
	}
}

func (s *Store) movingSources(ctx context.Context) ([]*Source, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+sourceColumns+` FROM sources s WHERE s.move_from IS NOT NULL AND NOT s.move_paused ORDER BY s.created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Source
	for rows.Next() {
		src, err := scanSourceRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, src)
	}
	return out, rows.Err()
}

// runMove 搬一个来源，直到搬完、被暂停或者出错。出错时停下来写明原因，等用户点继续
func (s *Service) runMove(parent context.Context, src *Source) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	s.moveMu.Lock()
	s.moving[src.ID] = cancel
	s.moveMu.Unlock()
	defer func() {
		s.moveMu.Lock()
		delete(s.moving, src.ID)
		s.moveMu.Unlock()
	}()
	// 拿到编号到登记好 cancel 之间可能刚被暂停、停止
	now, err := s.store.GetSource(ctx, src.OwnerID, src.ID)
	if err != nil || now.Move == nil || now.Move.Paused {
		return
	}
	err = s.moveFiles(ctx, now)
	switch {
	case parent.Err() != nil, errors.Is(err, errMoveStopped), errors.Is(err, context.Canceled):
		return // 相册关了（下次接着搬），或者用户暂停、停止了
	case err != nil:
		log.Printf("sources: moving %s to %s stopped: %v", now.Move.from, now.Path, err)
		_, err = s.db.ExecContext(parent, `UPDATE sources SET move_paused = true, move_error = $2 WHERE id = $1 AND move_from IS NOT NULL`, src.ID, err.Error())
	default:
		log.Printf("sources: moved %s to %s", now.Move.from, now.Path)
		_, err = s.db.ExecContext(parent, `UPDATE sources SET move_from = NULL, move_from_host = '', move_paused = false, move_error = '' WHERE id = $1`, src.ID)
		s.kickSources()
	}
	if err != nil {
		log.Printf("sources: saving the move failed: %v", err)
	}
}

func (s *Service) moveFiles(ctx context.Context, src *Source) error {
	from := src.Move.from
	// 新位置是开始时建好的。现在没有就是盘掉了：不能在挂载点下面新建，不然会写到系统盘里
	if !isDirNoLink(src.Path) {
		return errMoveAway
	}
	if !isDirNoLink(from) {
		var left int
		if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM assets WHERE starts_with(original_path, $1)`, from+"/").Scan(&left); err != nil {
			return err
		}
		if left > 0 {
			return errMoveAway
		}
		return nil // 已经搬空、连文件夹都删了
	}
	removeParts(src.Path)
	var files, bytes int64
	err := filepath.WalkDir(from, func(_ string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil && !d.IsDir() {
			files++
			if st, err := d.Info(); err == nil {
				bytes += st.Size()
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	m := src.Move
	m.FilesTotal, m.BytesTotal = m.Files+files, m.Bytes+bytes
	save := func() {
		if _, err := s.db.ExecContext(context.WithoutCancel(ctx), `UPDATE sources SET move_files = $2, move_bytes = $3, move_files_total = $4, move_bytes_total = $5 WHERE id = $1`,
			src.ID, m.Files, m.Bytes, m.FilesTotal, m.BytesTotal); err != nil {
			log.Printf("sources: saving the progress failed: %v", err)
		}
	}
	save()
	defer save()
	uid, gid := ownerOf(src.Path)
	saved, start := time.Now(), m.Bytes
	failed, row := 0, 0
	var why error
	err = filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if path == from {
				return errMoveAway
			}
			failed, why = failed+1, err
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(from, path)
		size, err := s.moveFile(ctx, path, src.Path, rel, uid, gid, func(n int64) {
			if time.Since(saved) > time.Second {
				m.Bytes = start + n
				save()
				saved = time.Now()
			}
		})
		m.Bytes = start
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, errMoveNoSpace):
			return err
		case err != nil:
			log.Printf("sources: cannot move %s: %v", path, err)
			failed, why, row = failed+1, err, row+1
			if !isDirNoLink(src.Path) {
				return errMoveAway
			}
			if row >= 20 {
				return fmt.Errorf("很多文件没能移动：%w", plainCause(why))
			}
			return nil
		}
		row = 0
		start += size
		m.Bytes = start
		m.Files++
		if time.Since(saved) > time.Second {
			save()
			saved = time.Now()
		}
		return nil
	})
	if err != nil {
		return err
	}
	removeEmptyTree(from)
	if failed > 0 {
		return fmt.Errorf("有 %d 个文件没能移动：%w", failed, plainCause(why))
	}
	return nil
}

// plainCause 去掉错误里容器内的路径，只留原因
func plainCause(err error) error {
	var p *fs.PathError
	if errors.As(err, &p) {
		return p.Err
	}
	var l *os.LinkError
	if errors.As(err, &l) {
		return l.Err
	}
	return err
}

// moveFile 把 from 搬到 root/rel，同时改数据库里的路径，返回文件大小。重名而内容不一样时加 -1、-2，不会覆盖
func (s *Service) moveFile(ctx context.Context, from, root, rel string, uid, gid int, step func(int64)) (int64, error) {
	st, err := os.Lstat(from)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil // 搬的过程中被删了
	}
	if err != nil {
		return 0, err
	}
	dir := filepath.Join(root, filepath.Dir(rel))
	if err := mkdirAllOwned(root, dir, uid, gid); err != nil {
		return 0, noSpace(err)
	}
	if !st.Mode().IsRegular() {
		if st.Mode()&os.ModeSymlink == 0 {
			return 0, errors.New("这不是普通文件")
		}
		to, err := os.Readlink(from)
		if err == nil {
			err = os.Symlink(to, filepath.Join(dir, filepath.Base(rel)))
		}
		if err == nil {
			err = os.Remove(from)
		}
		return 0, err
	}
	dest := filepath.Join(dir, filepath.Base(rel))
	if _, err := os.Lstat(dest); err == nil && s.leftover(ctx, from, dest, st) {
		// 上次搬到一半：新的已经放好了，只差改路径、删老的
		return st.Size(), s.settle(ctx, from, dest)
	}
	var out string
	err = os.Link(from, dest) // 同一个盘上不用复制
	for i := 1; errors.Is(err, os.ErrExist) && i < 1000; i++ {
		ext := filepath.Ext(rel)
		dest = filepath.Join(dir, fmt.Sprintf("%s-%d%s", strings.TrimSuffix(filepath.Base(rel), ext), i, ext))
		err = os.Link(from, dest)
	}
	if err != nil {
		if out, err = copyOver(ctx, from, dest, st, uid, gid, step); err != nil {
			return 0, noSpace(err)
		}
		dest = out
	}
	if err := s.settle(ctx, from, dest); err != nil {
		return 0, err
	}
	return st.Size(), nil
}

// settle 把数据库里的路径从 from 改成 dest，然后删掉 from；改不了就删掉 dest，老的还在
func (s *Service) settle(ctx context.Context, from, dest string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err == nil {
		defer tx.Rollback()
		if _, err = tx.ExecContext(ctx, `UPDATE assets SET original_path = $2 WHERE original_path = $1`, from, dest); err == nil {
			if _, err = tx.ExecContext(ctx, `DELETE FROM library_files a USING library_files b WHERE a.path = $2 AND b.path = $1 AND a.source_id IS NOT DISTINCT FROM b.source_id`, from, dest); err == nil {
				_, err = tx.ExecContext(ctx, `UPDATE library_files SET path = $2, seen_at = now() WHERE path = $1`, from, dest)
			}
		}
		if err == nil {
			err = tx.Commit()
		}
	}
	if err != nil {
		// 提交时断开的话不知道改没改成：新的留着，下次再对
		var now int
		if s.db.QueryRowContext(context.WithoutCancel(ctx), `SELECT count(*) FROM assets WHERE original_path = $1`, dest).Scan(&now) == nil && now == 0 {
			os.Remove(dest)
		}
		return err
	}
	if err := os.Remove(from); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// leftover 是 dest 就是 from 搬过去的那一份：内容一样，而且不是另一张照片的原文件
func (s *Service) leftover(ctx context.Context, from, dest string, st fs.FileInfo) bool {
	to, err := os.Lstat(dest)
	if err != nil || !to.Mode().IsRegular() || to.Size() != st.Size() {
		return false
	}
	var old, now int
	if s.db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE original_path = $1), count(*) FILTER (WHERE original_path = $2) FROM assets WHERE original_path IN ($1, $2)`, from, dest).Scan(&old, &now) != nil || old > 0 && now > 0 {
		return false
	}
	if os.SameFile(st, to) {
		return true
	}
	a, err := sha1File(from)
	if err != nil {
		return false
	}
	b, err := sha1File(dest)
	return err == nil && string(a) == string(b)
}

const movePart = ".moving-"

// removeParts 删掉上次复制到一半断电、被强行停止时留下的临时文件
func removeParts(root string) {
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		if id, ok := strings.CutPrefix(d.Name(), movePart); ok && uuid.Validate(id) == nil {
			_ = os.Remove(p)
		}
		return nil
	})
}

// copyOver 把 from 复制成 dest（重名时加 -1、-2），返回真正的名字。先写成隐藏的临时文件，写完、存到盘上再改名，
// 这样中途断了也不会留下看起来正常、其实不全的照片
func copyOver(ctx context.Context, from, dest string, st fs.FileInfo, uid, gid int, step func(int64)) (string, error) {
	in, err := os.Open(from)
	if err != nil {
		return "", err
	}
	defer in.Close()
	part := filepath.Join(filepath.Dir(dest), movePart+uuid.NewString())
	out, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	defer os.Remove(part)
	var n int64
	buf := make([]byte, 1<<20)
	for err == nil {
		if err = ctx.Err(); err != nil {
			break
		}
		var k int
		k, err = in.Read(buf)
		if k > 0 {
			if _, werr := out.Write(buf[:k]); werr != nil {
				err = werr
				break
			}
			n += int64(k)
			step(n)
		}
	}
	if err == io.EOF {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && n != st.Size() {
		err = errors.New("文件在移动的时候变了")
	}
	if err != nil {
		return "", err
	}
	_ = os.Chmod(part, st.Mode().Perm())
	if sys, ok := st.Sys().(*syscall.Stat_t); ok {
		uid, gid = int(sys.Uid), int(sys.Gid)
	}
	giveTo(part, uid, gid)
	if err := os.Chtimes(part, st.ModTime(), st.ModTime()); err != nil {
		return "", err
	}
	ext := filepath.Ext(dest)
	stem := strings.TrimSuffix(dest, ext)
	for i := 0; i < 1000; i++ {
		name := dest
		if i > 0 {
			name = fmt.Sprintf("%s-%d%s", stem, i, ext)
		}
		err := os.Link(part, name)
		if err == nil {
			return name, nil
		}
		if errors.Is(err, os.ErrExist) {
			continue
		}
		// 这个盘不支持硬链接（U 盘的 exFAT、网络共享）：没有重名的就改名
		if _, serr := os.Lstat(name); serr == nil {
			continue
		}
		if err := os.Rename(part, name); err != nil {
			return "", err
		}
		return name, nil
	}
	return "", fmt.Errorf("too many files with the same name: %s", dest)
}

func noSpace(err error) error {
	if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) {
		return errMoveNoSpace
	}
	return err
}

func isDirNoLink(p string) bool {
	st, err := os.Lstat(p)
	return err == nil && st.IsDir()
}

func ownerOf(p string) (uid, gid int) {
	if st, err := os.Stat(p); err == nil {
		if sys, ok := st.Sys().(*syscall.Stat_t); ok {
			return int(sys.Uid), int(sys.Gid)
		}
	}
	return -1, -1
}

// removeEmptyTree 从里往外删掉空文件夹，root 空了也删；还有文件的留着
func removeEmptyTree(root string) {
	var dirs []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			dirs = append(dirs, p)
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i]) // 只删得掉空的
	}
}

// ---- 接口 ----

// moveSource 开始把一个来源搬到 path 里面（文件夹名字不变）。POST /api/sources/{id}/move {"path": 宿主机上的文件夹}
func (s *Service) moveSource(w http.ResponseWriter, r *http.Request) {
	src, ok := s.mySource(w, r)
	if !ok {
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	if !decode(w, r, &req) {
		return
	}
	u := auth.UserFrom(r.Context())
	refuse := func(code int, msg string) { httpx.Error(w, code, msg) }
	if s.hostCheck == nil {
		refuse(http.StatusForbidden, "这里不能移动照片来源")
		return
	}
	if src.Move != nil {
		refuse(http.StatusConflict, "这个文件夹正在移动")
		return
	}
	old, err := s.hostCheck(r.Context(), u.Name, src.HostPath)
	if err != nil {
		refuse(http.StatusBadRequest, err.Error())
		return
	}
	to, err := s.hostCheck(r.Context(), u.Name, strings.TrimSpace(req.Path))
	if err != nil {
		refuse(http.StatusBadRequest, err.Error())
		return
	}
	root, ok := toContainer(s.hostMounts, to.Path)
	switch {
	case !old.Read || !old.Write:
		refuse(http.StatusForbidden, "你只能看这个文件夹，不能移动它")
		return
	case old.Fixed != "":
		refuse(http.StatusConflict, old.Fixed)
		return
	case !to.Read || !to.Write:
		refuse(http.StatusForbidden, "你不能往这个位置写文件")
		return
	case !ok:
		refuse(http.StatusForbidden, "这个位置没有挂载进相册，暂时不能用")
		return
	}
	name := filepath.Base(old.Path)
	dest, destHost := filepath.Join(root, name), filepath.Join(to.Path, name)
	switch {
	case destHost == old.Path:
		refuse(http.StatusConflict, "这个文件夹已经在这里了")
		return
	case within(old.Path, destHost):
		refuse(http.StatusConflict, "不能移到它自己里面")
		return
	}
	for _, own := range s.ownDirs(r.Context()) {
		if own != "" && (within(own, dest) || sameDirAbove(own, dest)) {
			refuse(http.StatusForbidden, "这是相册自己存数据的位置，换一个文件夹")
			return
		}
	}
	// 别人也在用这个文件夹，或者里面还有单独添加的文件夹：搬走会影响它们
	path := filepath.Clean(src.Path)
	var others, inside int
	if err := s.db.QueryRowContext(r.Context(), `
		SELECT (SELECT count(*) FROM assets WHERE starts_with(original_path, $2) AND uploaded_by IS DISTINCT FROM $1)
		     + (SELECT count(*) FROM sources WHERE owner_id <> $1 AND (path = $3 OR starts_with(path, $2))),
		       (SELECT count(*) FROM sources WHERE id <> $4 AND owner_id = $1 AND starts_with(path, $2))`,
		u.ID, path+"/", path, src.ID).Scan(&others, &inside); err != nil {
		httpx.InternalError(w, err)
		return
	}
	switch {
	case others > 0:
		refuse(http.StatusConflict, "还有别的成员在用这个文件夹，不能移动")
		return
	case inside > 0:
		refuse(http.StatusConflict, "这个文件夹里还有单独添加的文件夹，先把它移除再移动")
		return
	}
	var size int64
	if err := s.db.QueryRowContext(r.Context(), `SELECT COALESCE(sum(file_size), 0) FROM assets WHERE starts_with(original_path, $1)`, path+"/").Scan(&size); err != nil {
		httpx.InternalError(w, err)
		return
	}
	if !sameDisk(path, root) && !hasRoom(root, size) {
		refuse(http.StatusInsufficientStorage, "新位置放不下这些照片")
		return
	}

	// 正在扫描这个来源的话让它停下，等它放手（最多等手上的一个文件）
	s.moveMu.Lock()
	s.holdScan[src.ID] = true
	s.moveMu.Unlock()
	s.scanMu.Lock()
	defer func() {
		s.scanMu.Unlock()
		s.moveMu.Lock()
		delete(s.holdScan, src.ID)
		s.moveMu.Unlock()
	}()
	s.homeMu.Lock() // 上传正在问照片存到哪
	defer s.homeMu.Unlock()
	uid, gid := ownerOf(path)
	if err := os.Mkdir(dest, 0o775); errors.Is(err, os.ErrExist) {
		list, rerr := os.ReadDir(dest)
		if rerr != nil || len(list) > 0 || !isDirNoLink(dest) {
			refuse(http.StatusConflict, fmt.Sprintf("那里已经有一个「%s」了，换一个文件夹", name))
			return
		}
	} else if err != nil {
		refuse(http.StatusBadRequest, "不能在这个位置新建文件夹")
		return
	} else {
		giveTo(dest, uid, gid)
		_ = os.Chmod(dest, 0o775)
	}
	res, err := s.db.ExecContext(r.Context(), `
		UPDATE sources SET path = $2, host_path = $3, read_only = false, last_error = '', home_moved = auto, move_from = $4, move_from_host = $5,
		       move_paused = false, move_error = '', move_files = 0, move_files_total = 0, move_bytes = 0, move_bytes_total = 0
		WHERE id = $1 AND move_from IS NULL`, src.ID, dest, destHost, path, old.Path)
	if err != nil {
		os.Remove(dest)
		if strings.Contains(err.Error(), "sources_owner_id_path_key") {
			refuse(http.StatusConflict, "已经添加过这个文件夹了")
			return
		}
		httpx.InternalError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		refuse(http.StatusConflict, "这个文件夹正在移动")
		return
	}
	s.kickMoves()
	s.replySource(w, r, u.ID, src.ID)
}

// stopMove 不搬了：已经搬走的留在新位置，没搬的留在老位置，老位置单独成为一个来源，照片都还在。DELETE /api/sources/{id}/move
func (s *Service) stopMove(w http.ResponseWriter, r *http.Request) {
	src, ok := s.mySource(w, r)
	if !ok {
		return
	}
	if src.Move == nil {
		httpx.Error(w, http.StatusConflict, "现在没有在移动")
		return
	}
	s.pauseMove(r.Context(), src.ID)
	if err := s.waitMove(r.Context(), src.ID); err != nil {
		httpx.InternalError(w, err)
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		httpx.InternalError(w, err)
		return
	}
	defer tx.Rollback()
	var left *uuid.UUID
	from := src.Move.from
	err = tx.QueryRowContext(r.Context(), `
		INSERT INTO sources (owner_id, path, host_path, label, enabled, read_only)
		SELECT owner_id, move_from, move_from_host, label, enabled, false FROM sources
		WHERE id = $1 AND EXISTS (SELECT 1 FROM assets WHERE source_id = $1 AND starts_with(original_path, $2)) RETURNING id`, src.ID, from+"/").Scan(&left)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	if err == nil && left != nil {
		if _, err = tx.ExecContext(r.Context(), `UPDATE assets SET source_id = $2 WHERE source_id = $1 AND starts_with(original_path, $3)`, src.ID, left, from+"/"); err == nil {
			_, err = tx.ExecContext(r.Context(), `UPDATE library_files SET source_id = $2 WHERE source_id = $1 AND starts_with(path, $3)`, src.ID, left, from+"/")
		}
	}
	if err == nil {
		_, err = tx.ExecContext(r.Context(), `UPDATE sources SET move_from = NULL, move_from_host = '', move_paused = false, move_error = '' WHERE id = $1`, src.ID)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		httpx.InternalError(w, err)
		return
	}
	s.kickSources()
	s.replySource(w, r, src.OwnerID, src.ID)
}

// setMovePaused 暂停、继续；继续时清掉上次停下的原因
func (s *Service) setMovePaused(ctx context.Context, id uuid.UUID, paused bool) {
	if paused {
		s.pauseMove(ctx, id)
		return
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE sources SET move_paused = false, move_error = '' WHERE id = $1 AND move_from IS NOT NULL`, id); err == nil {
		s.kickMoves()
	}
}

func (s *Service) pauseMove(ctx context.Context, id uuid.UUID) {
	if _, err := s.db.ExecContext(ctx, `UPDATE sources SET move_paused = true WHERE id = $1 AND move_from IS NOT NULL`, id); err != nil {
		log.Printf("sources: pausing the move failed: %v", err)
	}
	s.moveMu.Lock()
	if cancel := s.moving[id]; cancel != nil {
		cancel()
	}
	s.moveMu.Unlock()
}

// waitMove 等正在搬的那个文件放手
func (s *Service) waitMove(ctx context.Context, id uuid.UUID) error {
	for {
		s.moveMu.Lock()
		_, on := s.moving[id]
		s.moveMu.Unlock()
		if !on {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// scanHeld 是这个来源马上要搬，扫描要停下
func (s *Service) scanHeld(id uuid.UUID) bool {
	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	return s.holdScan[id]
}

// sameDisk 是两个文件夹在同一个盘上
func sameDisk(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	if err != nil {
		return false
	}
	p, ok := x.Sys().(*syscall.Stat_t)
	q, ok2 := y.Sys().(*syscall.Stat_t)
	return ok && ok2 && p.Dev == q.Dev
}

// sameDirAbove 是 path（可能还不存在）在 own 里面，即使是从另一个挂载看到的同一个文件夹
func sameDirAbove(own, path string) bool {
	o, err := os.Stat(own)
	if err != nil {
		return false
	}
	for p := filepath.Dir(path); ; p = filepath.Dir(p) {
		if st, err := os.Stat(p); err == nil && os.SameFile(o, st) {
			return true
		}
		if p == filepath.Dir(p) {
			return false
		}
	}
}

// mySource 取地址里那个来源，必须是自己的；不行时已经回答过了
func (s *Service) mySource(w http.ResponseWriter, r *http.Request) (*Source, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "编号不对")
		return nil, false
	}
	src, err := s.store.GetSource(r.Context(), auth.UserID(r.Context()), id)
	if errors.Is(err, ErrNotFound) {
		httpx.Error(w, http.StatusNotFound, "没有这个来源")
		return nil, false
	} else if err != nil {
		httpx.InternalError(w, err)
		return nil, false
	}
	return src, true
}

func (s *Service) replySource(w http.ResponseWriter, r *http.Request, owner, id uuid.UUID) {
	src, err := s.store.GetSource(r.Context(), owner, id)
	if err != nil {
		httpx.InternalError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, src)
}
