package assets

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/wanmory/wanmory/server/internal/auth"
)

// 来源里的原文件被删了（在 YesNAS 的「文件」里、SMB 上……），相册里也不再有：照片记录、缩略图、预览图一起删掉。
// 放回来（从回收站恢复、手机重新备份）时当作新文件再导入。
// 盘没挂上时文件也「不见了」，那不是删除，什么都不动：扫描时记下每个文件在哪个挂载点下面，
// 文件不见了、但它的位置现在属于另一个挂载点，就是那块盘不在。
// 挪了地方、改了名的不算删除，所以总是先扫新文件（见 importSourceFile），再清理

const (
	goneEvery = 10 * time.Second // 看照片的时候，隔这么久才再看一次文件夹有没有变
	goneWait  = 2 * time.Second  // 打开相册时最多等这么久，等不到就在后台接着做
	goneKept  = 5000             // 记住最近清掉的这么多张，告诉正开着的网页
)

// goneState 是清理用到的、只在内存里的东西
type goneState struct {
	mu      sync.Mutex
	dirs    map[uuid.UUID]map[string]time.Time // 来源 → 上次扫描时每个文件夹的修改时间
	looks   map[uuid.UUID]*look                // 成员 → 最近一次看
	removed []removedAsset
	dropped time.Time // 记不下、已经忘掉的最晚一张是什么时候清掉的
}

// look 是看一次某个成员的文件夹：done 在做完时关上，next 是什么时候可以再看（做完才有）
type look struct {
	done  chan struct{}
	start time.Time
	next  time.Time
}

type removedAsset struct {
	id uuid.UUID
	at time.Time
}

func (g *goneState) remember(ids []uuid.UUID, at time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, id := range ids {
		g.removed = append(g.removed, removedAsset{id, at})
	}
	if n := len(g.removed) - goneKept; n > 0 {
		g.dropped = g.removed[n-1].at
		g.removed = slices.Clone(g.removed[n:])
	}
}

// since 是 t 之后清掉的照片。more 为 true 表示记不全了，网页应该重新加载
func (g *goneState) since(t time.Time) (ids []uuid.UUID, more bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	ids = []uuid.UUID{}
	for _, r := range g.removed {
		if r.at.After(t) {
			ids = append(ids, r.id)
		}
	}
	return ids, g.dropped.After(t)
}

// saw 记下一次扫描看到的文件夹
func (g *goneState) saw(source uuid.UUID, dirs map[string]time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.dirs == nil {
		g.dirs = map[uuid.UUID]map[string]time.Time{}
	}
	g.dirs[source] = dirs
}

// changed 是上次扫描之后变过（或者没了）的文件夹；scanned 是启动后扫描过没有
func (g *goneState) changed(source uuid.UUID) (out map[string]time.Time, scanned bool) {
	g.mu.Lock()
	dirs, scanned := g.dirs[source]
	g.mu.Unlock()
	out = map[string]time.Time{}
	for d, was := range dirs { // saw 每次换一个新的 map，不会改这个
		if st, err := os.Lstat(d); err != nil {
			out[d] = time.Time{}
		} else if !st.ModTime().Equal(was) {
			out[d] = st.ModTime()
		}
	}
	return out, scanned
}

// freshen 在有人看相册时清掉已经被删的照片，不用等 15 分钟一次的扫描。平时只看文件夹的修改时间，很快；
// 等到做完，或者从开始算最多等 goneWait。同时来的几个请求等同一次，拿到的数据是一致的
func (s *Service) freshen(ctx context.Context) {
	user := auth.UserID(ctx)
	if user == uuid.Nil {
		return
	}
	g := &s.gone
	g.mu.Lock()
	l := g.looks[user]
	if l == nil || (!l.next.IsZero() && time.Now().After(l.next)) {
		l = &look{done: make(chan struct{}), start: time.Now()}
		if g.looks == nil {
			g.looks = map[uuid.UUID]*look{}
		}
		g.looks[user] = l
		go func() {
			// 请求结束了也接着做
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Minute)
			defer cancel()
			if err := s.checkGone(ctx, user); err != nil {
				log.Printf("sources: looking for deleted photos failed: %v", err)
			}
			g.mu.Lock()
			l.next = time.Now().Add(max(goneEvery, 10*time.Since(l.start))) // 文件很多、盘很慢时少看几次
			g.mu.Unlock()
			close(l.done)
		}()
	}
	g.mu.Unlock()
	select {
	case <-l.done:
	case <-time.After(time.Until(l.start.Add(goneWait))):
	case <-ctx.Done():
	}
}

// checkGone 看 user 的来源里有没有照片的原文件不见了；有就把他的来源都扫一遍（可能只是挪了地方），再清理
func (s *Service) checkGone(ctx context.Context, user uuid.UUID) error {
	list, err := s.store.ListSources(ctx, user)
	if err != nil {
		return err
	}
	list = slices.DeleteFunc(list, func(src *Source) bool { return !src.Enabled || src.Move != nil })
	for _, src := range list {
		dirs, scanned := s.gone.changed(src.ID)
		if !scanned { // 刚启动：不等定时的那次，现在就扫
			s.scanSources(ctx, list)
			for _, src := range list {
				if _, scanned := s.gone.changed(src.ID); !scanned {
					s.gone.saw(src.ID, nil) // 现在扫不了（盘不在……），等定时的，不要每次都来
				}
			}
			return nil
		}
		if len(dirs) == 0 {
			continue
		}
		files, err := s.sourceFiles(ctx, &src.ID)
		if err != nil {
			return err
		}
		for _, f := range files {
			if _, ok := dirs[filepath.Dir(f.path)]; ok && f.asset != uuid.Nil && missing(f.path) {
				s.scanSources(ctx, list)
				return nil
			}
		}
	}
	return nil
}

// sourceFile 是来源里扫到过的一个文件。asset 为空的是重复的，或者照片已经永久删除、只留着文件的
type sourceFile struct {
	path     string
	asset    uuid.UUID
	mount    *string
	since    time.Time // 什么时候扫到的
	size     int64
	checksum []byte
}

// sourceFiles 是来源里记着的所有文件；source 为空的是老的全局照片目录
func (s *Service) sourceFiles(ctx context.Context, source *uuid.UUID) ([]sourceFile, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT COALESCE(a.original_path, l.path), a.id, l.mount, COALESCE(l.seen_at, a.created_at), COALESCE(a.file_size, 0), a.checksum
		FROM (SELECT * FROM library_files WHERE source_id IS NOT DISTINCT FROM $1) l
		FULL JOIN (SELECT * FROM assets WHERE source_id IS NOT DISTINCT FROM $1) a ON a.original_path = l.path
		WHERE a.source_id IS NOT NULL OR l.path IS NOT NULL`, source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []sourceFile
	for rows.Next() {
		var f sourceFile
		var id *uuid.UUID
		if err := rows.Scan(&f.path, &id, &f.mount, &f.since, &f.size, &f.checksum); err != nil {
			return nil, err
		}
		if id != nil {
			f.asset = *id
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func missing(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, fs.ErrNotExist)
}

// removeGone 清掉一个来源里原文件已经被删的照片，返回清掉几张。要在扫描成功之后做
func (s *Service) removeGone(ctx context.Context, source *uuid.UUID) (int, error) {
	s.scanMu.Lock() // 移动位置时不能做：文件正在换地方
	defer s.scanMu.Unlock()
	var owner uuid.UUID
	root := s.libraryDir
	if source != nil {
		src, err := scanSourceRow(s.db.QueryRowContext(ctx, `SELECT `+sourceColumns+` FROM sources s WHERE s.id = $1`, *source))
		if errors.Is(err, ErrNotFound) {
			return 0, nil
		}
		if err != nil || src.Move != nil || s.scanHeld(src.ID) {
			return 0, err
		}
		owner, root = src.OwnerID, src.Path
	}
	mounts, err := readMounts()
	if err != nil {
		return 0, err // 分不清是不是盘没挂上，不动
	}
	files, err := s.sourceFiles(ctx, source)
	if err != nil {
		return 0, err
	}
	found := map[string][]string{} // 挂载点 → 要记下来的文件
	var gone []sourceFile
	for _, f := range files {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		at := mountOf(mounts, f.path)
		if _, err := os.Lstat(f.path); err == nil {
			if f.mount == nil || *f.mount != at {
				found[at] = append(found[at], f.path)
			}
		} else if errors.Is(err, fs.ErrNotExist) && within(root, f.path) && deleted(f, at, mounts) {
			// 不在来源里面的是来源换过位置，老的位置可能只是盘不在，不动
			gone = append(gone, f)
		}
	}
	for at, paths := range found {
		for part := range slices.Chunk(paths, 5000) {
			if _, err := s.db.ExecContext(ctx, `UPDATE library_files SET mount = $2 WHERE source_id IS NOT DISTINCT FROM $1 AND path = ANY($3)`, source, at, part); err != nil {
				return 0, err
			}
		}
	}
	if len(gone) == 0 {
		return 0, nil
	}
	return s.dropGone(ctx, source, owner, gone)
}

// deleted 是不见了的文件 f 是不是真的被删了；at 是它的位置现在属于哪个挂载点
func deleted(f sourceFile, at string, mounts []string) bool {
	if f.mount != nil {
		return *f.mount == at
	}
	// 以前扫到的，没记过在哪块盘上。它自己的文件夹还在、里面还有东西，就是被删了
	dir := filepath.Dir(f.path)
	if list, err := os.ReadDir(dir); err == nil && len(list) > 0 {
		return true
	}
	// 不然看最近的还在的文件夹：扫到这个文件之后变过，就是从里面删的。没挂上盘的挂载点是空的，挂上之前就没再变过；
	// 盘不在时连挂载点也没有的，找到的是放挂载点的地方（/mnt），它自己也是一个挂载点，不动
	for missing(dir) {
		dir = filepath.Dir(dir)
	}
	st, err := os.Lstat(dir)
	return err == nil && st.ModTime().After(f.since) && !slices.Contains(mounts, dir)
}

// dropGone 删掉 gone 的照片记录、缩略图和预览图。同一个人的来源里还有内容一样的另一份时，照片改用那一份，不删
func (s *Service) dropGone(ctx context.Context, source *uuid.UUID, owner uuid.UUID, gone []sourceFile) (int, error) {
	copies, err := s.spareCopies(ctx, source, owner)
	if err != nil {
		return 0, err
	}
	var files []string
	var ids []uuid.UUID
	for _, f := range gone {
		if ctx.Err() != nil {
			break
		}
		if !missing(f.path) {
			continue // 正好放回来了
		}
		if f.asset != uuid.Nil {
			if moved, err := s.useCopy(ctx, f, copies); err != nil {
				return len(ids), err
			} else if !moved {
				var thumb, preview *string
				rows, err := s.db.QueryContext(ctx, `DELETE FROM assets WHERE id = $1 AND original_path = $2 RETURNING thumbnail_path, preview_path`, f.asset, f.path)
				if err != nil {
					return len(ids), err
				}
				if rows.Next() {
					if err = rows.Scan(&thumb, &preview); err == nil {
						ids = append(ids, f.asset)
					}
				}
				rows.Close()
				if err = errors.Join(err, rows.Err()); err != nil {
					return len(ids), err
				}
				for _, p := range []*string{thumb, preview} {
					if p != nil {
						files = append(files, *p)
					}
				}
				files = withLarge(files, preview)
			}
		}
		// 忘掉这个路径：放回来时要再导入
		if _, err := s.db.ExecContext(ctx, `DELETE FROM library_files WHERE source_id IS NOT DISTINCT FROM $1 AND path = $2`, source, f.path); err != nil {
			return len(ids), err
		}
	}
	var res PurgeResult
	removeFiles(files, &res)
	if len(ids) > 0 {
		now, err := s.store.Now(ctx) // 网页用的是数据库的时间
		if err != nil {
			now = time.Now()
		}
		s.gone.remember(ids, now)
	}
	return len(ids), ctx.Err()
}

type spare struct {
	source *uuid.UUID
	path   string
}

// spareCopies 是扫到过、但没有自己照片记录的文件，按大小放好
func (s *Service) spareCopies(ctx context.Context, source *uuid.UUID, owner uuid.UUID) (map[int64][]spare, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT l.source_id, l.path FROM library_files l LEFT JOIN sources s ON s.id = l.source_id
		WHERE l.asset_id IS NULL AND (($1::uuid IS NULL AND l.source_id IS NULL) OR (s.owner_id = $2 AND s.enabled))`, source, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]spare{}
	for rows.Next() {
		var c spare
		if err := rows.Scan(&c.source, &c.path); err != nil {
			return nil, err
		}
		if st, err := os.Lstat(c.path); err == nil && st.Mode().IsRegular() {
			out[st.Size()] = append(out[st.Size()], c)
		}
	}
	return out, rows.Err()
}

func (s *Service) useCopy(ctx context.Context, f sourceFile, copies map[int64][]spare) (bool, error) {
	for _, c := range copies[f.size] {
		if sum, err := sha1File(c.path); err != nil || !bytes.Equal(sum, f.checksum) {
			continue
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return false, err
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(ctx, `UPDATE assets SET original_path = $2, source_id = $3 WHERE id = $1`, f.asset, c.path, c.source); err != nil {
			return false, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE library_files SET asset_id = $1 WHERE source_id IS NOT DISTINCT FROM $2 AND path = $3`, f.asset, c.source, c.path); err != nil {
			return false, err
		}
		return true, tx.Commit()
	}
	return false, nil
}

// readMounts 是现在挂着的所有挂载点。不是 Linux（开发时）返回空的，都当作在同一块盘上
func readMounts() ([]string, error) {
	data, err := os.ReadFile("/proc/self/mountinfo")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return parseMounts(string(data)), nil
}

// parseMounts 读 mountinfo：每行第 5 栏是挂载点，空格这些写成 \040
func parseMounts(info string) []string {
	unescape := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	var out []string
	for line := range strings.Lines(info) {
		if f := strings.Fields(line); len(f) > 4 {
			out = append(out, unescape.Replace(f[4]))
		}
	}
	return out
}

// mountOf 是 path 在哪个挂载点下面
func mountOf(mounts []string, path string) string {
	best := ""
	for _, m := range mounts {
		if len(m) > len(best) && (m == "/" || within(m, path)) {
			best = m
		}
	}
	return best
}
