package assets

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/wanmory/wanmory/server/internal/auth"
	"github.com/wanmory/wanmory/server/internal/db"
)

func TestCleanDeviceName(t *testing.T) {
	for in, want := range map[string]string{
		"Jay 的 iPhone": "Jay 的 iPhone", "../../etc": "etc", "a/b:c": "abc", " .. ": "", "": "",
	} {
		if got := cleanDeviceName(in); got != want {
			t.Errorf("%q → %q，应该是 %q", in, got, want)
		}
	}
}

// 成员在自己的文件夹里放了指向别处的链接：不能跟着写出去
func TestMkdirAllOwnedRefusesLinks(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	if err := os.Symlink(other, filepath.Join(root, "2025")); err != nil {
		t.Fatal(err)
	}
	if err := mkdirAllOwned(root, filepath.Join(root, "2025", "2025-06"), -1, -1); err == nil {
		t.Error("跟着链接建了文件夹")
	}
	if err := mkdirAllOwned(root, filepath.Join(root, "..", "x"), -1, -1); err == nil {
		t.Error("建到外面去了")
	}
	if err := mkdirAllOwned(root, filepath.Join(root, "2026", "2026-01"), -1, -1); err != nil {
		t.Error(err)
	}
}

// 上传的照片存到哪：要真的数据库（WANMORY_TEST_DATABASE_URL，用一个空的库）和 exiftool，没有就跳过
func TestSaveUploads(t *testing.T) {
	url := os.Getenv("WANMORY_TEST_DATABASE_URL")
	if _, err := exec.LookPath("exiftool"); url == "" || err != nil {
		t.Skip("没有测试数据库或 exiftool")
	}
	ctx := t.Context()
	conn, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := db.Migrate(ctx, conn); err != nil {
		t.Fatal(err)
	}
	exif := NewExifPool(1)
	defer exif.Close()
	upload, host := t.TempDir(), t.TempDir()
	s := NewService(conn, exif, func(context.Context) (string, error) { return upload, nil }, t.TempDir())

	user := func() context.Context {
		u := &auth.User{Name: "t-" + uuid.NewString()}
		if err := conn.QueryRowContext(ctx, `INSERT INTO users (name, password_hash) VALUES ($1, 'x') RETURNING id`, u.Name).Scan(&u.ID); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = conn.Exec(`DELETE FROM assets WHERE uploaded_by = $1 OR uploaded_by IS NULL`, u.ID)
			_, _ = conn.Exec(`DELETE FROM users WHERE id = $1`, u.ID)
		})
		return auth.WithUser(ctx, u)
	}
	// 每个文件内容都不一样；taken 写进 EXIF
	file := func(taken string) string {
		p := filepath.Join(t.TempDir(), "upload") // 和 tus 的文件一样没有扩展名
		gif := append([]byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;"), uuid.NewString()...)
		if err := os.WriteFile(p, gif, 0o644); err != nil {
			t.Fatal(err)
		}
		if taken != "" {
			if out, err := exec.Command("exiftool", "-overwrite_original", "-XMP-exif:DateTimeOriginal="+taken, p).CombinedOutput(); err != nil {
				t.Fatal(err, string(out))
			}
		}
		return p
	}
	mtime := time.Date(2026, 3, 5, 12, 0, 0, 0, time.Local)
	check := func(a *Asset, dup bool, err error, want string) {
		t.Helper()
		if err != nil || dup {
			t.Fatal(dup, err)
		}
		if a.OriginalPath != want {
			t.Errorf("存到了 %s，应该是 %s", a.OriginalPath, want)
		}
		if _, err := os.Stat(want); err != nil {
			t.Error(err)
		}
	}

	// 单独运行（没放在 YesNAS 里）：和以前一样
	alone := user()
	a, dup, err := s.save(alone, file("2024:06:01 10:00:00"), "alone.gif", mtime, nil, "")
	check(a, dup, err, filepath.Join(upload, incomingDir, "alone.gif"))
	a, dup, err = s.save(alone, file(""), "alone-phone.gif", mtime, nil, "Phone")
	check(a, dup, err, filepath.Join(upload, incomingDir, "alone-phone.gif"))

	// 放在 YesNAS 里
	write, offline := true, false
	s.SetHostAccess(func(_ context.Context, _, p string) (*HostAccess, error) {
		return &HostAccess{Read: true, Write: write, Path: p}, nil
	}, []Mount{{Host: host, Container: host}})
	s.SetHomeFinder(func(_ context.Context, name string) (*HostHome, error) {
		if offline {
			return nil, ErrHostOffline
		}
		dir := filepath.Join(host, name)
		return &HostHome{Path: dir, UID: -1, GID: -1}, os.MkdirAll(dir, 0o755)
	})
	ann := user()
	home := filepath.Join(host, auth.UserFrom(ann).Name)

	// 网页：按拍摄时间放，不是文件的修改时间；归自动来源，扫描不会再导一遍；不建相册
	web := file("2024:06:01 10:00:00")
	a, dup, err = s.save(ann, web, "web.gif", mtime, nil, "")
	check(a, dup, err, filepath.Join(home, "2024", "2024-06", "web.gif"))
	if a.SourceID == nil || a.UploadedBy == nil || *a.UploadedBy != auth.UserID(ann) {
		t.Error("没有记在成员自己的来源下", a.SourceID, a.UploadedBy)
	}
	count := func(q string) (n int) {
		t.Helper()
		if err := conn.QueryRowContext(ctx, q, auth.UserID(ann)).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(`SELECT count(*) FROM albums WHERE owner_id = $1`); n != 0 {
		t.Error("网页上传建了相册", n)
	}
	// 没有拍摄时间的用修改时间，文件名里有日期的按文件名
	a, dup, err = s.save(ann, file(""), "plain.gif", mtime, nil, "")
	check(a, dup, err, filepath.Join(home, "2026", "2026-03", "plain.gif"))
	a, dup, err = s.save(ann, file(""), "IMG_20230708_101112.gif", mtime, nil, "")
	check(a, dup, err, filepath.Join(home, "2023", "2023-07", "IMG_20230708_101112.gif"))
	// 同一张再传一次：不多存一份
	if b, dup, err := s.save(ann, web, "again.gif", mtime, nil, ""); err != nil || !dup || b.FileName != "web.gif" {
		t.Error("重复的又存了一份", b, dup, err)
	}

	// 手机备份：在自己的备份文件夹里，放进同名相册
	a, dup, err = s.save(ann, file("2024:06:01 10:00:00"), "phone.gif", mtime, nil, "My/Phone")
	check(a, dup, err, filepath.Join(home, "MyPhone", "2026", "2026-03", "phone.gif"))
	if n := count(`SELECT count(*) FROM albums WHERE owner_id = $1 AND name = 'MyPhone'`); n != 1 {
		t.Error("没有备份相册", n)
	}

	// 扫描不会把刚存的再导入一遍
	src, err := s.store.GetSource(ctx, auth.UserID(ann), *a.SourceID)
	if err != nil {
		t.Fatal(err)
	}
	if n, _, err := s.scanSource(ctx, src); n != 0 || err != nil {
		t.Error("扫描又导入了", n, err)
	}

	// 不支持的文件照样拒绝，不会改存到上传目录
	if _, _, err := s.save(ann, file(""), "a.txt", mtime, nil, ""); !errors.Is(err, errUnsupported) {
		t.Error(err)
	}
	// 存不了就说明原因，不存到上传目录去
	refuse := func(device string, want int) {
		t.Helper()
		_, _, err := s.save(ann, file(""), "refused.gif", mtime, nil, device)
		if status, _, msg, ok := saveError(err); !ok || status != want || msg == "" {
			t.Error(status, err)
		}
		if _, err := os.Stat(filepath.Join(upload, incomingDir, "refused.gif")); err == nil {
			t.Error("存到上传目录去了")
		}
	}
	write = false
	refuse("", http.StatusForbidden)
	refuse("Phone", http.StatusForbidden)
	write, offline = true, true
	refuse("", http.StatusServiceUnavailable)
	offline = false
	if _, err := s.homeFor(ann, 1<<60); !errors.Is(err, errNoSpace) {
		t.Error(err)
	}
	if status, _, _, ok := saveError(errNoSpace); !ok || status != http.StatusInsufficientStorage {
		t.Error(status)
	}

	// 先把整个个人文件夹（包含「照片」）加成了来源：照样能存，记在那个来源下
	bob := user()
	whole, err := s.store.AddSource(ctx, auth.UserID(bob), host, host, "all", false)
	if err != nil {
		t.Fatal(err)
	}
	a, dup, err = s.save(bob, file(""), "bob.gif", mtime, nil, "")
	check(a, dup, err, filepath.Join(host, auth.UserFrom(bob).Name, "2026", "2026-03", "bob.gif"))
	if a.SourceID == nil || *a.SourceID != whole.ID {
		t.Error("没有记在包含它的来源下", a.SourceID)
	}

	// 新成员一次传好几张：只登记一次，都存得进
	cat := user()
	var wg sync.WaitGroup
	for range 6 {
		f := file("")
		wg.Go(func() {
			if _, _, err := s.save(cat, f, "many.gif", mtime, nil, ""); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if list, err := s.store.ListSources(ctx, auth.UserID(cat)); len(list) != 1 || err != nil {
		t.Error(list, err)
	}
}

func TestHasRoom(t *testing.T) {
	dir := t.TempDir()
	if !hasRoom(dir, 1) {
		t.Skip("这台电脑的磁盘快满了")
	}
	if hasRoom(dir, 1<<60) {
		t.Error("放不下的说放得下")
	}
	if !hasRoom(filepath.Join(dir, "none"), 1<<60) {
		t.Error("查不到空间时不该拦")
	}
}
