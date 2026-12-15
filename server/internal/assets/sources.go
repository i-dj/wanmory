package assets

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/wanmory/wanmory/server/internal/auth"
	"github.com/wanmory/wanmory/server/internal/httpx"
)

// 照片来源：每个人添加的文件夹（我的文件里的、共享盘里的……），相册定时扫描、原地导入（不复制、不移动）。
// 照片归来源的主人（assets.uploaded_by），所以「默认只有主人看得到、分享才能看」的规则原样适用；
// 同一个文件夹可以被多个人添加，每人各有一份照片记录（收藏、星级、相册、隐藏都是各人自己的）。
// 来源里的照片永久删除时，原文件留着，只是相册里不再有。设计见 docs/sources-design.md

const sourceEvery = 15 * time.Minute

// SourceGuard 决定一个人能不能把某个位置当作来源：返回容器里的路径，以及这个位置对他是不是只读。
// 放在 YesNAS 里时由 YesNAS 确认他有读权限，单独运行时只有管理员能加、并且限于允许浏览的目录（见 main.go）
type SourceGuard func(ctx context.Context, user *auth.User, hostPath string) (path string, readOnly bool, err error)

// ErrSourceRefused 是不能把这个位置当作来源（没有权限、不在允许的范围里……），错误信息可以直接给人看
var ErrSourceRefused = errors.New("不能把这个文件夹添加为照片来源")

// Source 是一个照片来源
type Source struct {
	ID         uuid.UUID  `json:"id"`
	OwnerID    uuid.UUID  `json:"owner_id"`
	Path       string     `json:"path"`      // 容器里的路径
	HostPath   string     `json:"host_path"` // 选的时候的路径，显示用
	Label      string     `json:"label"`
	Enabled    bool       `json:"enabled"`
	ReadOnly   bool       `json:"read_only"`
	LastScanAt *time.Time `json:"last_scan_at"`
	LastError  string     `json:"last_error"`
	Photos     int        `json:"photos"`
	CreatedAt  time.Time  `json:"created_at"`
}

const sourceColumns = `s.id, s.owner_id, s.path, s.host_path, s.label, s.enabled, s.read_only, s.last_scan_at, s.last_error, s.created_at,
	(SELECT count(*) FROM assets a WHERE a.source_id = s.id AND a.deleted_at IS NULL)`

func scanSourceRow(row interface{ Scan(...any) error }) (*Source, error) {
	var src Source
	err := row.Scan(&src.ID, &src.OwnerID, &src.Path, &src.HostPath, &src.Label, &src.Enabled, &src.ReadOnly,
		&src.LastScanAt, &src.LastError, &src.CreatedAt, &src.Photos)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &src, err
}

// ListSources 是 user 自己添加的来源（别人的不给看，管理员也一样）
func (s *Store) ListSources(ctx context.Context, user uuid.UUID) ([]*Source, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+sourceColumns+` FROM sources s WHERE s.owner_id = $1 ORDER BY s.created_at`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Source{}
	for rows.Next() {
		src, err := scanSourceRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, src)
	}
	return out, rows.Err()
}

// GetSource 取 user 自己的一个来源
func (s *Store) GetSource(ctx context.Context, user, id uuid.UUID) (*Source, error) {
	return scanSourceRow(s.db.QueryRowContext(ctx, `SELECT `+sourceColumns+` FROM sources s WHERE s.id = $1 AND s.owner_id = $2`, id, user))
}

// enabledSources 是所有启用的来源，定时扫描用
func (s *Store) enabledSources(ctx context.Context) ([]*Source, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+sourceColumns+` FROM sources s WHERE s.enabled ORDER BY s.created_at`)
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

// AddSource 添加一个来源。同一个人不能添加互相包含的两个文件夹（会重复导入）
func (s *Store) AddSource(ctx context.Context, owner uuid.UUID, path, hostPath, label string, readOnly bool) (*Source, error) {
	mine, err := s.ListSources(ctx, owner)
	if err != nil {
		return nil, err
	}
	for _, m := range mine {
		if within(m.Path, path) || within(path, m.Path) {
			return nil, fmt.Errorf("%w：和已经添加的「%s」重叠", ErrSourceRefused, m.Label)
		}
	}
	var id uuid.UUID
	if err := s.db.QueryRowContext(ctx, `
		INSERT INTO sources (owner_id, path, host_path, label, read_only) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		owner, path, hostPath, label, readOnly).Scan(&id); err != nil {
		return nil, err
	}
	return s.GetSource(ctx, owner, id)
}

// within 是 p 是不是 dir 本身或者在它里面
func within(dir, p string) bool {
	dir, p = filepath.Clean(dir), filepath.Clean(p)
	return p == dir || strings.HasPrefix(p, dir+string(filepath.Separator))
}

// RemoveSource 删掉一个来源和它导入的所有照片记录（缩略图、预览图一起删）。原文件不动
func (s *Store) RemoveSource(ctx context.Context, owner, id uuid.UUID) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var found uuid.UUID
	if err := tx.QueryRowContext(ctx, `SELECT id FROM sources WHERE id = $1 AND owner_id = $2`, id, owner).Scan(&found); errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	} else if err != nil {
		return 0, err
	}
	rows, err := tx.QueryContext(ctx, `DELETE FROM assets WHERE source_id = $1 RETURNING thumbnail_path, preview_path`, id)
	if err != nil {
		return 0, err
	}
	var files []string
	n := 0
	for rows.Next() {
		var thumb, preview *string
		if err := rows.Scan(&thumb, &preview); err != nil {
			rows.Close()
			return 0, err
		}
		n++
		for _, p := range []*string{thumb, preview} {
			if p != nil {
				files = append(files, *p)
			}
		}
		files = withLarge(files, preview)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sources WHERE id = $1`, id); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	var res PurgeResult
	res.store = s
	removeFiles(files, &res)
	return n, nil
}

func (s *Store) sourcePaths(ctx context.Context, source uuid.UUID) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path FROM library_files WHERE source_id = $1`, source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		seen[p] = true
	}
	return seen, rows.Err()
}

func (s *Store) finishScan(ctx context.Context, source uuid.UUID, scanErr string) {
	if _, err := s.db.ExecContext(ctx, `UPDATE sources SET last_scan_at = now(), last_error = $2 WHERE id = $1`, source, scanErr); err != nil {
		log.Printf("sources: saving the scan result failed: %v", err)
	}
}

// SetHostAccess 设置向 YesNAS 问权限的办法和宿主机路径到容器路径的对应
func (s *Service) SetHostAccess(c HostChecker, mounts []Mount) { s.hostCheck, s.hostMounts = c, mounts }

// resolveHost 问 YesNAS：这个来源的主人现在还能不能读这个文件夹。返回容器里的路径、是否只读、要跳过的目录。
// ErrHostOffline 表示盘不在；没有读权限返回 errNoAccess
func (s *Service) resolveHost(ctx context.Context, user, hostPath string) (path string, readOnly bool, skip []string, err error) {
	a, err := s.hostCheck(ctx, user, hostPath)
	if err != nil {
		return "", false, nil, err
	}
	if !a.Read {
		return "", false, nil, errNoAccess
	}
	path, ok := toContainer(s.hostMounts, a.Path)
	if !ok {
		return "", false, nil, errors.New("这个位置没有挂载进相册，暂时不能用")
	}
	for _, d := range a.Skip {
		if c, ok := toContainer(s.hostMounts, d); ok {
			skip = append(skip, c)
		}
	}
	return path, !a.Write, skip, nil
}

var errNoAccess = errors.New("你现在没有读取这个文件夹的权限")

// SetSourceGuard 设置谁能把哪个位置当作来源，见 SourceGuard。没设置时不允许添加
func (s *Service) SetSourceGuard(g SourceGuard) { s.sourceGuard = g }

// RunSources 启动后过一会儿扫一遍所有来源，之后每 15 分钟扫一遍；添加来源、点「现在扫描」会马上扫（见 kickSources）
func (s *Service) RunSources(ctx context.Context) {
	timer := time.NewTimer(25 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-s.sourceKick:
		}
		s.scanAllSources(ctx)
		timer.Reset(sourceEvery)
	}
}

func (s *Service) kickSources() {
	select {
	case s.sourceKick <- struct{}{}:
	default:
	}
}

func (s *Service) scanAllSources(ctx context.Context) {
	list, err := s.store.enabledSources(ctx)
	if err != nil {
		log.Printf("sources: listing failed: %v", err)
		return
	}
	for _, src := range list {
		if ctx.Err() != nil {
			return
		}
		n, err := s.scanSource(ctx, src)
		switch {
		case err != nil:
			log.Printf("sources: scanning %s failed: %v", src.Path, err)
		case n > 0:
			log.Printf("sources: imported %d new files from %s; reading metadata, making thumbnails and running AI next", n, src.Path)
		}
	}
}

// scanSource 扫一个来源，新的照片、视频原地导入，返回新导入了几个。
// 文件夹读不了（盘没挂上、权限没了）时只记下原因、什么也不动：照片先留着，盘回来后自动恢复
func (s *Service) scanSource(ctx context.Context, src *Source) (int, error) {
	var skip []string
	if s.hostCheck != nil {
		name, err := s.store.userName(ctx, src.OwnerID)
		if err != nil {
			return 0, err
		}
		path, readOnly, sk, err := s.resolveHost(ctx, name, src.HostPath)
		switch {
		case errors.Is(err, ErrHostOffline), errors.Is(err, errNoAccess):
			s.store.finishScan(ctx, src.ID, err.Error()) // 照片先留着，不动
			return 0, nil
		case err != nil:
			return 0, err // YesNAS 暂时问不到，下次再扫；上次的结果不变
		}
		skip = sk
		if path != src.Path || readOnly != src.ReadOnly {
			src.Path, src.ReadOnly = path, readOnly
			if _, err := s.db.ExecContext(ctx, `UPDATE sources SET path = $2, read_only = $3 WHERE id = $1`, src.ID, path, readOnly); err != nil {
				return 0, err
			}
		}
	}
	if st, err := os.Stat(src.Path); err != nil || !st.IsDir() {
		msg := "找不到这个文件夹（盘没有挂上，或者文件夹被移走、改名了）"
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			msg = "读不了这个文件夹：" + err.Error()
		}
		s.store.finishScan(ctx, src.ID, msg)
		return 0, nil
	}
	seen, err := s.store.sourcePaths(ctx, src.ID)
	if err != nil {
		return 0, err
	}
	added := 0
	err = filepath.WalkDir(src.Path, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return nil // 读不了的目录跳过，接着扫别的
		}
		name := d.Name()
		if d.IsDir() {
			if path != src.Path && (skipDir(name) || isSkipped(skip, path)) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") || seen[path] || !d.Type().IsRegular() {
			return nil
		}
		if _, err := kindOf(name); err != nil {
			return nil
		}
		ok, err := s.importSourceFile(ctx, src, path)
		if err != nil {
			log.Printf("sources: importing %s failed: %v", path, err)
			return nil
		}
		if ok {
			added++
		}
		return nil
	})
	if errors.Is(err, context.Canceled) {
		return added, nil
	}
	s.store.finishScan(ctx, src.ID, "")
	return added, err
}

func isSkipped(skip []string, path string) bool {
	for _, d := range skip {
		if within(d, path) {
			return true
		}
	}
	return false
}

func (s *Store) userName(ctx context.Context, id uuid.UUID) (string, error) {
	var name string
	err := s.db.QueryRowContext(ctx, `SELECT name FROM users WHERE id = $1`, id).Scan(&name)
	return name, err
}

// importSourceFile 导入来源里的一个文件，归来源的主人。同一个人名下已经有内容一样的就不再导入（只记下扫到过）；
// 别人名下有同样的不算：每人各有一份
func (s *Service) importSourceFile(ctx context.Context, src *Source, path string) (bool, error) {
	st, err := os.Stat(path)
	if err != nil || st.Size() == 0 {
		return false, err
	}
	kind, _ := kindOf(path)
	sum, err := sha1File(path)
	if err != nil {
		return false, err
	}
	var dup uuid.UUID
	switch err := s.db.QueryRowContext(ctx, `SELECT id FROM assets WHERE checksum = $1 AND uploaded_by = $2 LIMIT 1`, sum, src.OwnerID).Scan(&dup); {
	case err == nil:
		return false, s.store.rememberLibraryFile(ctx, &src.ID, path, nil)
	case !errors.Is(err, sql.ErrNoRows):
		return false, err
	}
	a := &Asset{
		Type:         kind.typ,
		OriginalPath: path,
		FileName:     filepath.Base(path),
		FileSize:     st.Size(),
		FileMtime:    st.ModTime(),
		Checksum:     sum,
		MimeType:     kind.mime,
		UploadedBy:   &src.OwnerID,
		SourceID:     &src.ID,
	}
	if err := s.insertWithJob(ctx, a); err != nil {
		return false, err
	}
	return true, s.store.rememberLibraryFile(ctx, &src.ID, path, &a.ID)
}

// ---- 接口 ----

type addSourceRequest struct {
	Path  string `json:"path"` // 在 YesNAS（或服务器）上选的路径
	Label string `json:"label"`
}

func (s *Service) listSources(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListSources(r.Context(), auth.UserID(r.Context()))
	if err != nil {
		httpx.InternalError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, list)
}

func (s *Service) addSource(w http.ResponseWriter, r *http.Request) {
	var req addSourceRequest
	if !decode(w, r, &req) {
		return
	}
	u := auth.UserFrom(r.Context())
	req.Path = strings.TrimSpace(req.Path)
	if req.Path == "" {
		httpx.Error(w, http.StatusBadRequest, "要选一个文件夹")
		return
	}
	var path string
	var readOnly bool
	if s.hostCheck != nil {
		var err error
		path, readOnly, _, err = s.resolveHost(r.Context(), u.Name, req.Path)
		switch {
		case errors.Is(err, ErrHostOffline):
			httpx.Error(w, http.StatusBadRequest, err.Error())
			return
		case err != nil:
			httpx.Error(w, http.StatusForbidden, err.Error())
			return
		}
	} else if s.sourceGuard == nil {
		httpx.Error(w, http.StatusForbidden, "这里还不能添加照片来源")
		return
	} else {
		var err error
		path, readOnly, err = s.sourceGuard(r.Context(), u, req.Path)
		if err != nil {
			httpx.Error(w, http.StatusForbidden, err.Error())
			return
		}
	}
	path = filepath.Clean(path)
	if st, err := os.Stat(path); err != nil || !st.IsDir() {
		httpx.Error(w, http.StatusBadRequest, "找不到这个文件夹")
		return
	}
	// 不能是相册自己的数据（上传的照片、缩略图），不然会把它们当成来源里的照片再导入一遍
	for _, own := range s.ownDirs(r.Context()) {
		if own != "" && (within(own, path) || within(path, own)) {
			httpx.Error(w, http.StatusForbidden, "这是相册自己存数据的位置，不能当作来源")
			return
		}
	}
	label := strings.TrimSpace(req.Label)
	if label == "" {
		label = filepath.Base(path)
	}
	src, err := s.store.AddSource(r.Context(), u.ID, path, req.Path, label, readOnly)
	switch {
	case errors.Is(err, ErrSourceRefused):
		httpx.Error(w, http.StatusConflict, err.Error())
		return
	case err != nil && strings.Contains(err.Error(), "sources_owner_id_path_key"):
		httpx.Error(w, http.StatusConflict, "已经添加过这个文件夹了")
		return
	case err != nil:
		httpx.InternalError(w, err)
		return
	}
	s.kickSources()
	httpx.JSON(w, http.StatusCreated, src)
}

// ownDirs 是相册自己存数据的几个位置
func (s *Service) ownDirs(ctx context.Context) []string {
	dirs := []string{s.thumbsDir, s.tusDir}
	if s.uploadDir != nil {
		if d, err := s.uploadDir(ctx); err == nil {
			dirs = append(dirs, d)
		}
	}
	return dirs
}

type updateSourceRequest struct {
	Enabled *bool   `json:"enabled"`
	Label   *string `json:"label"`
}

func (s *Service) updateSource(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "编号不对")
		return
	}
	var req updateSourceRequest
	if !decode(w, r, &req) {
		return
	}
	user := auth.UserID(r.Context())
	if _, err := s.store.GetSource(r.Context(), user, id); errors.Is(err, ErrNotFound) {
		httpx.Error(w, http.StatusNotFound, "没有这个来源")
		return
	} else if err != nil {
		httpx.InternalError(w, err)
		return
	}
	if req.Label != nil {
		label := strings.TrimSpace(*req.Label)
		if label == "" {
			httpx.Error(w, http.StatusBadRequest, "名称不能为空")
			return
		}
		if _, err := s.db.ExecContext(r.Context(), `UPDATE sources SET label = $2 WHERE id = $1`, id, label); err != nil {
			httpx.InternalError(w, err)
			return
		}
	}
	if req.Enabled != nil {
		if _, err := s.db.ExecContext(r.Context(), `UPDATE sources SET enabled = $2 WHERE id = $1`, id, *req.Enabled); err != nil {
			httpx.InternalError(w, err)
			return
		}
		if *req.Enabled {
			s.kickSources()
		}
	}
	src, err := s.store.GetSource(r.Context(), user, id)
	if err != nil {
		httpx.InternalError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, src)
}

func (s *Service) deleteSource(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "编号不对")
		return
	}
	n, err := s.store.RemoveSource(r.Context(), auth.UserID(r.Context()), id)
	if errors.Is(err, ErrNotFound) {
		httpx.Error(w, http.StatusNotFound, "没有这个来源")
		return
	} else if err != nil {
		httpx.InternalError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]int{"removed": n})
}

func (s *Service) scanNow(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "编号不对")
		return
	}
	if _, err := s.store.GetSource(r.Context(), auth.UserID(r.Context()), id); errors.Is(err, ErrNotFound) {
		httpx.Error(w, http.StatusNotFound, "没有这个来源")
		return
	} else if err != nil {
		httpx.InternalError(w, err)
		return
	}
	s.kickSources()
	w.WriteHeader(http.StatusAccepted)
}

// writableSources 是 u 自己的来源里现在能连原文件一起删的：来源本身不是只读，并且（放在 YesNAS 里时）YesNAS 现在还确认他有写权限。
// 返回 来源编号 → 来源文件夹。每次删除前都重新问，不信以前存下的
func (s *Service) writableSources(ctx context.Context, u *auth.User) (map[uuid.UUID]string, error) {
	list, err := s.store.ListSources(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]string{}
	for _, src := range list {
		if src.ReadOnly {
			continue
		}
		if s.hostCheck != nil {
			path, readOnly, _, err := s.resolveHost(ctx, u.Name, src.HostPath)
			if err != nil || readOnly || path != src.Path {
				continue // 没有写权限了、盘不在、路径变了：这个来源的原文件不删
			}
		}
		out[src.ID] = src.Path
	}
	return out, nil
}

// purgePreview 在永久删除前告诉前端：选中的照片里有几张来自照片来源、其中几张能连原文件一起删，
// 还有几位别的成员也添加了同一个文件夹、会一起失去这些原文件。POST /api/assets/purge/preview，请求体同 purge
func (s *Service) purgePreview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []uuid.UUID `json:"ids"`
		All bool        `json:"all"`
	}
	if !decode(w, r, &req) {
		return
	}
	u := auth.UserFrom(r.Context())
	writable, err := s.writableSources(r.Context(), u)
	if err != nil {
		httpx.InternalError(w, err)
		return
	}
	ids := make([]string, 0, len(writable))
	for id := range writable {
		ids = append(ids, id.String())
	}
	q := `SELECT count(*) FILTER (WHERE a.source_id IS NOT NULL),
	             count(*) FILTER (WHERE a.source_id = ANY($2::uuid[])),
	             count(DISTINCT o.uploaded_by) FILTER (WHERE a.source_id = ANY($2::uuid[]))
	      FROM assets a
	      LEFT JOIN assets o ON o.original_path = a.original_path AND o.uploaded_by IS DISTINCT FROM a.uploaded_by AND o.deleted_at IS NULL
	      WHERE a.deleted_at IS NOT NULL AND a.uploaded_by = $1`
	args := []any{u.ID, pqArray(ids)}
	if !req.All {
		q += ` AND a.id = ANY($3::uuid[])`
		args = append(args, uuidStrings(req.IDs))
	}
	var inSources, deletable, others int
	if err := s.db.QueryRowContext(r.Context(), q, args...).Scan(&inSources, &deletable, &others); err != nil {
		httpx.InternalError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]int{"in_sources": inSources, "deletable": deletable, "others": others})
}

func pqArray(ids []string) string { return "{" + strings.Join(ids, ",") + "}" }
