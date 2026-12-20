package assets

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/wanmory/wanmory/server/internal/auth"
)

// 放在 YesNAS 里时，登录的人上传的照片不进公共的上传目录，而是存进他自己的「照片」文件夹：
//   网页上传   <照片文件夹>/2025/2025-06/IMG_0001.jpg
//   手机备份   <照片文件夹>/<备份名>/2025/2025-06/IMG_0001.jpg，并且放进他自己的同名相册「<备份名>」
// 备份名是用户在手机 App 的同步设置里起的，App 通过上传信息里的 device 带上来。
// 「照片」文件夹由 YesNAS 建（在「我的文件」下面），相册问 YesNAS 它在哪（HomeFinder），
// 登记成一个自动来源（sources.auto）：不能移除，只能暂停。存进去的文件马上记在这个来源下，扫描时不会再导入一遍。
// 存不了（没有可用空间、不能写、找不到文件夹）就告诉上传的人，不存到别处去。没放在 YesNAS 里的相册存进上传目录。

// SetHomeFinder 设置怎么问 YesNAS 成员的「照片」文件夹在哪；不设置就都存进上传目录
func (s *Service) SetHomeFinder(f HomeFinder) { s.homeFinder = f }

// cleanDeviceName 把用户起的备份名变成能当文件夹名的样子；空的返回 ""
func cleanDeviceName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == 0x7f || strings.ContainsRune(`/\:*?"<>|`, r) {
			return -1
		}
		return r
	}, strings.TrimSpace(name))
	name = strings.Trim(name, ". ")
	if utf8.RuneCountInString(name) > 60 {
		name = string([]rune(name)[:60])
	}
	return name
}

// 存不进「照片」文件夹的几种原因，原样显示给上传的人（见 saveError）
var (
	errNoSpace      = errors.New("个人文件夹没有可用空间了")
	errHomeReadOnly = errors.New("你对自己的照片文件夹没有写入权限")
	errHomeAway     = errors.New("找不到你的照片文件夹，可能是硬盘没有挂上，或者没有「文件」的权限")
)

// homeFolder 是成员的「照片」文件夹：容器里的路径、要改成的属主，以及成员的所有来源
type homeFolder struct {
	Dir      string
	UID, GID int
	Sources  []*Source
}

// sourceOf 是 path 所在的来源。一般就是自动登记的那个；成员自己先添加了包含「照片」的文件夹时是他添加的，
// 先添加了「照片」里面的某个文件夹时可能没有（nil），照片就和普通上传的一样
func (h *homeFolder) sourceOf(path string) *uuid.UUID {
	var best *Source
	for _, src := range h.Sources {
		if within(src.Path, path) && (best == nil || len(src.Path) > len(best.Path)) {
			best = src // 来源可以一层套一层，算在最里面的
		}
	}
	if best == nil {
		return nil
	}
	return &best.ID
}

// ensureHome 问 YesNAS 成员的照片文件夹，没有登记成来源就登记（文件夹换了位置就跟着改）。
// 和成员自己添加的来源重叠时不登记，照样能存。不能写时返回 errHomeReadOnly
func (s *Service) ensureHome(ctx context.Context, owner uuid.UUID) (*homeFolder, error) {
	if s.homeFinder == nil || s.hostCheck == nil {
		return nil, errors.New("not embedded in YesNAS")
	}
	name, err := s.store.userName(ctx, owner)
	if err != nil {
		return nil, err
	}
	if moved, err := s.movedHome(ctx, owner); moved != nil || err != nil {
		return s.homeAt(ctx, name, owner, moved, err)
	}
	h, err := s.homeFinder(ctx, name)
	if err != nil {
		return nil, err
	}
	dir, readOnly, _, err := s.resolveHost(ctx, name, h.Path)
	if err != nil {
		return nil, err
	}
	if readOnly {
		return nil, errHomeReadOnly
	}
	dir = filepath.Clean(dir)
	s.homeMu.Lock()
	defer s.homeMu.Unlock()
	mine, err := s.store.ListSources(ctx, owner)
	if err != nil {
		return nil, err
	}
	var src *Source
	for _, m := range mine {
		if m.Auto {
			src = m
		}
	}
	switch {
	case src != nil && (src.Path != dir || src.HostPath != h.Path):
		// 文件夹被换了位置：跟着改，已经导入的照片记录按新路径再对一遍（原来的路径找不到时，下次扫描会当作没挂上，照片先留着）
		if _, err := s.db.ExecContext(ctx, `UPDATE sources SET path = $2, host_path = $3, read_only = false WHERE id = $1`, src.ID, dir, h.Path); err != nil {
			return nil, err
		}
		src.Path, src.HostPath = dir, h.Path
	case src == nil:
		src, err = s.store.addSource(ctx, owner, dir, h.Path, filepath.Base(dir), false, true)
		if errors.Is(err, ErrSourceRefused) {
			break
		}
		if err != nil {
			return nil, err
		}
		mine = append(mine, src)
		s.kickSources()
	}
	return &homeFolder{Dir: dir, UID: h.UID, GID: h.GID, Sources: mine}, nil
}

// movedHome 是成员移到别处的「照片」文件夹（见 move.go），没移过是 nil
func (s *Service) movedHome(ctx context.Context, owner uuid.UUID) (*Source, error) {
	src, err := scanSourceRow(s.db.QueryRowContext(ctx, `SELECT `+sourceColumns+` FROM sources s WHERE s.owner_id = $1 AND s.auto AND s.home_moved`, owner))
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return src, nil
}

// homeAt 是移到了 src 的「照片」文件夹：位置以来源里记的为准，不再问 YesNAS（问了它会在老地方再建一个空的）
func (s *Service) homeAt(ctx context.Context, name string, owner uuid.UUID, src *Source, err error) (*homeFolder, error) {
	if err != nil {
		return nil, err
	}
	dir, readOnly, _, err := s.resolveHost(ctx, name, src.HostPath)
	if err != nil {
		return nil, err
	}
	if readOnly {
		return nil, errHomeReadOnly
	}
	mine, err := s.store.ListSources(ctx, owner)
	if err != nil {
		return nil, err
	}
	uid, gid := ownerOf(dir)
	return &homeFolder{Dir: filepath.Clean(dir), UID: uid, GID: gid, Sources: mine}, nil
}

// ensureHomes 给每个有账号的成员登记好「照片」文件夹；问不到（没有个人文件夹、盘没挂上）的跳过，下次再来
func (s *Service) ensureHomes(ctx context.Context) {
	if s.homeFinder == nil {
		return
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM users ORDER BY created_at`)
	if err != nil {
		return
	}
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		if _, err := s.ensureHome(ctx, id); err != nil && !errors.Is(err, ErrHostOffline) {
			log.Printf("sources: photos folder of %s: %v", id, err)
		}
	}
}

// save 把收到的文件 src 入库（参数和返回值见 ingest）：放在 YesNAS 里时存进上传人自己的「照片」文件夹，单独运行时存进上传目录。
// device 是手机的备份名，网页上传没有
func (s *Service) save(ctx context.Context, src, name string, mtime time.Time, sum []byte, device string) (*Asset, bool, error) {
	if s.savesHome(ctx) {
		return s.ingestHome(ctx, src, name, mtime, sum, cleanDeviceName(device))
	}
	return s.ingest(ctx, src, name, mtime, sum)
}

func (s *Service) savesHome(ctx context.Context) bool {
	return s.homeFinder != nil && auth.UserID(ctx) != uuid.Nil
}

// homeFor 是上传人的「照片」文件夹，而且放得下 size 字节。存不了时返回上面几种错误之一
func (s *Service) homeFor(ctx context.Context, size int64) (*homeFolder, error) {
	home, err := s.ensureHome(ctx, auth.UserID(ctx))
	switch {
	case errors.Is(err, errHomeReadOnly), errors.Is(err, errNoAccess):
		return nil, errHomeReadOnly
	case err != nil:
		return nil, fmt.Errorf("%w: %w", errHomeAway, err)
	case !hasRoom(home.Dir, size):
		return nil, errNoSpace
	}
	return home, nil
}

// saveError 是存不进「照片」文件夹时回给上传的人的状态码和原因；别的错误 ok 是 false。
// 手机 App 碰到 507 会提示空间不够，这几种都会过一会儿自己再试
func saveError(err error) (status int, code, msg string, ok bool) {
	switch {
	case errors.Is(err, errNoSpace):
		return http.StatusInsufficientStorage, "ERR_DISK_FULL", errNoSpace.Error(), true
	case errors.Is(err, errHomeReadOnly):
		return http.StatusForbidden, "ERR_NO_ACCESS", errHomeReadOnly.Error(), true
	case errors.Is(err, errHomeAway):
		return http.StatusServiceUnavailable, "ERR_NO_FOLDER", errHomeAway.Error(), true
	}
	return 0, "", "", false
}

// homeDir 是文件在「照片」文件夹里该放的位置。手机带上来的 mtime 就是拍摄时间；
// 网页上传的 mtime 常常是下载、复制的时间，所以先读拍摄时间（没有的按文件名猜），都没有才用 mtime
func (s *Service) homeDir(ctx context.Context, src, name string, mtime time.Time, device string) string {
	if device == "" && s.exif != nil {
		if tags, err := s.readExif(ctx, src); err == nil {
			if m, err := parseMetadata(tags); err == nil {
				s.guessTaken(&Asset{OriginalPath: src, FileName: name, FileMtime: mtime}, &m)
				var offset *string
				if v, ok := firstString(tags, "OffsetTimeOriginal", "OffsetTime"); ok {
					offset = &v
				}
				if m.TakenAt != nil {
					return uploadFolder(m.TakenAt, offset, mtime)
				}
			}
		}
	}
	return filepath.Join(device, mtime.Format("2006"), mtime.Format("2006-01"))
}

// ingestHome 把上传的一个文件存进成员的「照片」文件夹（见 homeDir）并入库；有备份名 device 时还放进相册「<备份名>」。
// 返回的 dup 表示成员名下已经有内容一样的照片（不再存一份，也不放进备份相册）
func (s *Service) ingestHome(ctx context.Context, src, name string, mtime time.Time, sum []byte, device string) (*Asset, bool, error) {
	user := auth.UserID(ctx)
	name = cleanFileName(name)
	kind, err := kindOf(name)
	if err != nil {
		return nil, false, err
	}
	st, err := os.Stat(src)
	if err != nil {
		return nil, false, err
	}
	if sum == nil {
		if sum, err = sha1File(src); err != nil {
			return nil, false, err
		}
	}
	if existing, err := s.store.FindByChecksumFor(ctx, sum, user); err == nil {
		return existing, true, nil
	} else if !errors.Is(err, ErrNotFound) {
		return nil, false, err
	}
	home, err := s.homeFor(ctx, st.Size())
	if err != nil {
		return nil, false, err
	}
	if mtime.IsZero() {
		mtime = time.Now()
	}
	dir := filepath.Join(home.Dir, s.homeDir(ctx, src, name, mtime, device))
	if err := mkdirAllOwned(home.Dir, dir, home.UID, home.GID); err != nil {
		return nil, false, err
	}
	dest, err := placeUnique(src, dir, name)
	if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) {
		err = errNoSpace
	}
	if err != nil {
		return nil, false, err
	}
	source := home.sourceOf(dest)
	giveTo(dest, home.UID, home.GID)
	_ = os.Chmod(dest, 0o664)
	if err := os.Chtimes(dest, mtime, mtime); err != nil {
		os.Remove(dest)
		return nil, false, err
	}
	a := &Asset{
		Type:         kind.typ,
		OriginalPath: dest,
		FileName:     filepath.Base(dest),
		FileSize:     st.Size(),
		FileMtime:    mtime,
		Checksum:     sum,
		MimeType:     kind.mime,
		UploadedBy:   &user,
		SourceID:     source,
	}
	if err := s.insertWithJob(ctx, a); err != nil {
		// 扫描正好先把这个文件导入了：照片已经在库里，不是错
		if existing, ferr := s.store.FindByChecksumFor(ctx, sum, user); ferr == nil {
			return existing, true, nil
		}
		os.Remove(dest)
		return nil, false, err
	}
	if source != nil {
		if err := s.store.rememberLibraryFile(ctx, source, dest, &a.ID); err != nil {
			log.Printf("assets: remembering %s: %v", dest, err)
		}
	}
	if device != "" {
		if err := s.addToDeviceAlbum(ctx, user, device, a.ID); err != nil {
			log.Printf("assets: adding %s to the album %q: %v", dest, device, err)
		}
	}
	return a, false, nil
}

// addToDeviceAlbum 把照片放进成员自己的相册「<备份名>」，没有就建一个（私有的）
func (s *Service) addToDeviceAlbum(ctx context.Context, user uuid.UUID, name string, asset uuid.UUID) error {
	s.deviceMu.Lock()
	defer s.deviceMu.Unlock()
	var album uuid.UUID
	err := s.db.QueryRowContext(ctx, `SELECT id FROM albums WHERE owner_id = $1 AND name = $2 AND kind = 'normal' ORDER BY created_at LIMIT 1`, user, name).Scan(&album)
	if errors.Is(err, sql.ErrNoRows) {
		album, err = s.store.CreateAlbum(ctx, user, Sharing{Private: true}, name, nil, nil, false)
	}
	if err != nil {
		return err
	}
	return addToAlbum(ctx, s.db, album, user, []uuid.UUID{asset})
}

var warnedOwner sync.Once

// giveTo 把文件（文件夹）的属主改成 uid:gid，让成员在「文件」和 SMB 里能管理它。
// 相册进程平时就是 YesNAS 的那个账户（容器入口按数据目录的所有者降权，见 server/entrypoint.sh），这时归属本来就对，什么都不用做；
// 不一样、又没有权限改时只记一条警告，不让上传失败
func giveTo(path string, uid, gid int) {
	if uid < 0 || gid < 0 {
		return
	}
	if st, err := os.Lstat(path); err == nil {
		if sys, ok := st.Sys().(*syscall.Stat_t); ok && int(sys.Uid) == uid && int(sys.Gid) == gid {
			return
		}
	}
	if err := os.Lchown(path, uid, gid); err != nil {
		warnedOwner.Do(func() {
			log.Printf("assets: cannot give uploaded files to uid %d:%d (%v); they keep the owner the album runs as, which may not be what Files/SMB expect", uid, gid, err)
		})
	}
}

// mkdirAllOwned 建好 root 下面到 dir 的所有文件夹，新建的几层都交给 uid:gid（uid < 0 时不改）
func mkdirAllOwned(root, dir string, uid, gid int) error {
	rel, err := filepath.Rel(root, dir)
	if err != nil || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("%s is not inside %s", dir, root)
	}
	cur := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "." || part == "" {
			continue
		}
		cur = filepath.Join(cur, part)
		// 成员可以在自己的文件夹里放符号链接，而这里是以 root 写文件：碰到链接（或者不是文件夹的东西）就不写，免得写到别处去
		if st, err := os.Lstat(cur); err == nil {
			if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
				return fmt.Errorf("%s is a link or a file, not a folder", cur)
			}
			continue
		}
		if err := os.Mkdir(cur, 0o775); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		giveTo(cur, uid, gid)
		_ = os.Chmod(cur, 0o775)
	}
	return nil
}
