package assets

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/wanmory/wanmory/server/internal/auth"
	"github.com/wanmory/wanmory/server/internal/db"
)

func TestMountOf(t *testing.T) {
	mounts := parseMounts("22 1 0:20 / / rw - overlay overlay rw\n30 22 8:1 /mnt /host/mnt rw - ext4 /dev/sda1 rw\n31 30 8:2 / /host/mnt/my\\040disk rw - ext4 /dev/sdb1 rw\n")
	for path, want := range map[string]string{
		"/host/mnt/my disk/a.jpg": "/host/mnt/my disk", "/host/mnt/my disks/a.jpg": "/host/mnt", "/data/a.jpg": "/",
	} {
		if got := mountOf(mounts, path); got != want {
			t.Errorf("%s 在 %s，应该是 %s", path, got, want)
		}
	}
	if mountOf(nil, "/a") != "" {
		t.Error("没有挂载信息时应该是空的")
	}
}

// 原文件被删了，相册里的也跟着没有；挪走的、盘没挂上的不算。要真的数据库，没有就跳过（见 TestMoveSource）
func TestRemoveGone(t *testing.T) {
	url := os.Getenv("WANMORY_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("没有测试数据库")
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
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	thumbs := filepath.Join(root, "app", "thumbs")
	one, two := filepath.Join(root, "one"), filepath.Join(root, "two")
	s := NewService(conn, nil, func(context.Context) (string, error) { return filepath.Join(root, "app", "upload"), nil }, thumbs)
	offline := false
	s.SetHostAccess(func(_ context.Context, _, p string) (*HostAccess, error) {
		if offline {
			return nil, ErrHostOffline
		}
		return &HostAccess{Read: true, Write: true, Path: p}, nil
	}, []Mount{{Host: root, Container: root}})
	u := &auth.User{Name: "gone-" + uuid.NewString()}
	if err := conn.QueryRowContext(ctx, `INSERT INTO users (name, password_hash) VALUES ($1, 'x') RETURNING id`, u.Name).Scan(&u.ID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(`DELETE FROM assets WHERE uploaded_by = $1`, u.ID)
		_, _ = conn.Exec(`DELETE FROM users WHERE id = $1`, u.ID)
	})
	as := auth.WithUser(ctx, u)
	put := func(path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(filepath.Base(path)), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	s.Routes(mux)
	get := func(method, path, body string, want int) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(as)
		if strings.Contains(body, "ids=") {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		if want == http.StatusNotFound && w.Header().Get("Content-Disposition") != "" {
			t.Error("错误提示会被当成照片存下来")
		}
		out := map[string]any{}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	files := func() map[string]uuid.UUID {
		t.Helper()
		rows, err := conn.QueryContext(ctx, `SELECT original_path, id FROM assets WHERE uploaded_by = $1`, u.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]uuid.UUID{}
		for rows.Next() {
			var p string
			var id uuid.UUID
			if err := rows.Scan(&p, &id); err != nil {
				t.Fatal(err)
			}
			out[strings.TrimPrefix(p, root+"/")] = id
		}
		return out
	}
	has := func(what string, want ...string) map[string]uuid.UUID {
		t.Helper()
		got := files()
		for _, p := range want {
			if got[p] == uuid.Nil {
				t.Errorf("%s：没有 %s", what, p)
			}
		}
		if len(got) != len(want) {
			t.Errorf("%s：%v", what, got)
		}
		return got
	}
	remove := func(paths ...string) {
		t.Helper()
		for _, p := range paths {
			if err := os.RemoveAll(filepath.Join(root, p)); err != nil {
				t.Fatal(err)
			}
		}
	}
	// 下次打开相册时马上就看，不等 goneEvery
	again := func() {
		s.gone.mu.Lock()
		s.gone.looks = nil
		s.gone.mu.Unlock()
	}

	for _, p := range []string{"one/a.jpg", "one/b.jpg", "one/trip/c.jpg", "one/trip/d.jpg", "one/keep.jpg", "two/e.jpg"} {
		put(filepath.Join(root, p))
	}
	put(filepath.Join(one, "spare", "keep.jpg")) // 和 keep.jpg 内容一样，不多一张
	get("POST", "/api/sources", `{"path":"`+one+`"}`, 201)
	get("POST", "/api/sources", `{"path":"`+two+`"}`, 201)
	s.scanAllSources(ctx)
	was := files()
	if len(was) != 6 {
		t.Fatal(was)
	}
	// 给 a 做好缩略图、预览图、大图
	thumb, preview := filepath.Join(thumbs, "aa", "a-thumb.jpeg"), filepath.Join(thumbs, "aa", "a-preview.jpeg")
	for _, p := range []string{thumb, preview, largePath(preview)} {
		put(p)
	}
	a := was["one/a.jpg"]
	if _, err := conn.Exec(`UPDATE assets SET thumbnail_path = $2, preview_path = $3 WHERE id = $1`, a, thumb, preview); err != nil {
		t.Fatal(err)
	}
	shown := func() (n int, now string) { // 只数这个人的，别的测试也会留下照片
		t.Helper()
		page := get("GET", "/api/assets?limit=500", "", 200)
		for _, a := range page["items"].([]any) {
			if a.(map[string]any)["uploaded_by"] == u.ID.String() {
				n++
			}
		}
		return n, page["server_time"].(string)
	}
	n, since := shown()
	if n != 6 {
		t.Fatal(n)
	}

	// 删了一张、再把一张挪到另一个来源：打开相册马上就对，网页也知道拿掉哪张
	remove("one/a.jpg")
	get("GET", "/api/assets/"+a.String()+"/original", "", 404)
	get("POST", "/api/assets/download", "ids="+a.String(), 404)
	if err := os.Rename(filepath.Join(one, "b.jpg"), filepath.Join(two, "b.jpg")); err != nil {
		t.Fatal(err)
	}
	again()
	if n, _ := shown(); n != 5 {
		t.Error("打开相册还看得到删了的", n)
	}
	got := has("删了 a，挪了 b", "two/b.jpg", "one/trip/c.jpg", "one/trip/d.jpg", "one/keep.jpg", "two/e.jpg")
	if got["two/b.jpg"] != was["one/b.jpg"] {
		t.Error("挪走的变成了另一张：收藏、相册会丢")
	}
	for _, p := range []string{thumb, preview, largePath(preview)} {
		if !missing(p) {
			t.Error("还留着", p)
		}
	}
	removed := get("GET", "/api/assets/changes?since="+since, "", 200)["removed"].([]any)
	if !slices.Equal(removed, []any{a.String()}) {
		t.Error("网页不知道拿掉哪张", removed)
	}

	// 放回来：再导入
	put(filepath.Join(one, "a.jpg"))
	// 两份一样的删了一份：换成另一份，还是同一张
	remove("one/keep.jpg", "one/trip")
	s.scanAllSources(ctx)
	got = has("放回 a，删了 trip", "one/a.jpg", "two/b.jpg", "one/spare/keep.jpg", "two/e.jpg")
	if got["one/spare/keep.jpg"] != was["one/keep.jpg"] {
		t.Error("应该还是同一张")
	}
	put(filepath.Join(one, "trip", "c.jpg"))

	// 盘没挂上：来源整个问不到、来源里面的一块盘不在，都不动
	offline = true
	remove("two/e.jpg")
	s.scanAllSources(ctx)
	has("来源不在", "one/a.jpg", "two/b.jpg", "one/spare/keep.jpg", "two/e.jpg")
	offline = false
	if _, err := conn.Exec(`UPDATE library_files SET mount = '/another/drive' WHERE path = $1`, filepath.Join(two, "e.jpg")); err != nil {
		t.Fatal(err)
	}
	s.scanAllSources(ctx)
	has("里面的盘不在", "one/a.jpg", "two/b.jpg", "one/spare/keep.jpg", "two/e.jpg", "one/trip/c.jpg")

	// 以前扫到的，没记过在哪块盘上
	if _, err := conn.Exec(`UPDATE library_files SET mount = NULL WHERE path = $1`, filepath.Join(two, "e.jpg")); err != nil {
		t.Fatal(err)
	}
	s.scanAllSources(ctx)
	has("以前扫到的", "one/a.jpg", "two/b.jpg", "one/spare/keep.jpg", "one/trip/c.jpg")

	// 来源换了位置，新位置是空的：老的先留着
	var id uuid.UUID
	if err := conn.QueryRow(`UPDATE sources SET path = $2, host_path = $2 WHERE owner_id = $1 AND path = $3 RETURNING id`, u.ID, filepath.Join(root, "app"), two).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(two, two+"-away"); err != nil {
		t.Fatal(err)
	}
	s.scanAllSources(ctx)
	has("换了位置", "one/a.jpg", "two/b.jpg", "one/spare/keep.jpg", "one/trip/c.jpg")
	if err := os.Rename(two+"-away", two); err != nil {
		t.Fatal(err)
	}

	// 相册永久删除、只留着文件的，不会自己回来
	if _, err := conn.Exec(`DELETE FROM assets WHERE original_path = $1`, filepath.Join(one, "a.jpg")); err != nil {
		t.Fatal(err)
	}
	s.scanAllSources(ctx)
	has("永久删除的", "two/b.jpg", "one/spare/keep.jpg", "one/trip/c.jpg")

	// 文件也删了，又重新放进来（手机重新备份），中间没有扫描过：是新的文件，要导入
	remove("one/a.jpg")
	put(filepath.Join(one, "a.jpg"))
	if _, err := conn.Exec(`UPDATE library_files SET seen_at = now() - interval '1 hour' WHERE path = $1`, filepath.Join(one, "a.jpg")); err != nil {
		t.Fatal(err)
	}
	s.scanAllSources(ctx)
	has("重新备份的", "one/a.jpg", "two/b.jpg", "one/spare/keep.jpg", "one/trip/c.jpg")

	// 永久删除时一起删原文件的，马上忘掉这个路径
	a = files()["one/a.jpg"]
	var src uuid.UUID
	if err := conn.QueryRow(`UPDATE assets SET deleted_at = now() WHERE id = $1 RETURNING source_id`, a).Scan(&src); err != nil {
		t.Fatal(err)
	}
	if res, err := s.store.PurgeDeleted(ctx, []uuid.UUID{a}, &u.ID, u.ID, map[uuid.UUID]string{src: one}); err != nil || res.Removed != 1 {
		t.Fatal(res, err)
	}
	put(filepath.Join(one, "a.jpg"))
	s.scanAllSources(ctx)
	has("一起删了又放回来", "one/a.jpg", "two/b.jpg", "one/spare/keep.jpg", "one/trip/c.jpg")
}

// 以前扫到、没记过在哪块盘上的文件
func TestDeletedBefore(t *testing.T) {
	dir := t.TempDir()
	f := sourceFile{path: filepath.Join(dir, "trip", "a.jpg"), since: time.Now().Add(-time.Hour)}
	if !deleted(f, "", nil) {
		t.Error("扫到之后文件夹变过，应该是删了")
	}
	if deleted(f, "", []string{dir}) {
		t.Error("放挂载点的地方，可能是盘不在")
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(dir, old, old); err != nil {
		t.Fatal(err)
	}
	if deleted(f, "", nil) {
		t.Error("扫到之前就没再变过的空文件夹，可能是没挂上盘的挂载点")
	}
	if err := os.WriteFile(filepath.Join(dir, "b.jpg"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f.path = filepath.Join(dir, "a.jpg")
	if !deleted(f, "", []string{dir}) {
		t.Error("文件夹里还有别的，应该是删了")
	}
}

func TestGoneSince(t *testing.T) {
	var g goneState
	t0 := time.Now()
	id := uuid.New()
	g.remember([]uuid.UUID{id}, t0.Add(time.Second))
	if ids, more := g.since(t0); len(ids) != 1 || more {
		t.Error(ids, more)
	}
	if ids, more := g.since(t0.Add(2 * time.Second)); ids == nil || len(ids) != 0 || more {
		t.Error(ids, more)
	}
	g.remember(make([]uuid.UUID, goneKept), t0.Add(3*time.Second))
	if ids, more := g.since(t0); len(ids) != goneKept || !more {
		t.Error("忘掉了一张，应该让网页重新加载", len(ids), more)
	}
}
