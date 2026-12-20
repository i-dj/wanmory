package assets

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/wanmory/wanmory/server/internal/auth"
	"github.com/wanmory/wanmory/server/internal/db"
)

// 来源套来源、移动位置：要真的数据库（WANMORY_TEST_DATABASE_URL，用一个空的库），没有就跳过
func TestMoveSource(t *testing.T) {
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
	// host/disk 是系统盘，容器里从 all 和 own 两个挂载都看得到个人文件夹（own 是个符号链接，模拟另一个挂载）
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	disk, pool, people := filepath.Join(root, "disk"), filepath.Join(root, "pool"), filepath.Join(root, "disk", "people")
	data := filepath.Join(pool, "album", "data")
	for _, d := range []string{filepath.Join(people, "ann", "Photos"), filepath.Join(people, "bob"), pool, filepath.Join(data, "thumbs")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s := NewService(conn, nil, func(context.Context) (string, error) { return filepath.Join(data, "upload"), nil }, filepath.Join(data, "thumbs"))
	fixed := ""
	s.SetHostAccess(func(_ context.Context, user, p string) (*HostAccess, error) {
		if _, err := os.Stat(p); err != nil {
			return nil, ErrHostOffline
		}
		a := &HostAccess{Read: true, Write: !strings.HasSuffix(p, "locked"), Path: p, Fixed: fixed}
		if p == disk {
			a.Skip = []string{people}
		}
		return a, nil
	}, []Mount{{Host: root, Container: root}})
	s.SetHomeFinder(func(_ context.Context, name string) (*HostHome, error) {
		dir := filepath.Join(people, strings.Split(name, "-")[0], "Photos")
		return &HostHome{Path: dir, UID: -1, GID: -1}, os.MkdirAll(dir, 0o755)
	})
	user := func(name string) context.Context {
		u := &auth.User{Name: name + "-" + uuid.NewString()}
		if err := conn.QueryRowContext(ctx, `INSERT INTO users (name, password_hash) VALUES ($1, 'x') RETURNING id`, u.Name).Scan(&u.ID); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = conn.Exec(`DELETE FROM assets WHERE uploaded_by = $1`, u.ID)
			_, _ = conn.Exec(`DELETE FROM users WHERE id = $1`, u.ID)
		})
		return auth.WithUser(ctx, u)
	}
	put := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	s.Routes(mux)
	call := func(as context.Context, method, path, body string, want int) *Source {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(as))
		if w.Code != want {
			t.Fatalf("%s %s %s: %d %s", method, path, body, w.Code, w.Body)
		}
		var src Source
		_ = json.Unmarshal(w.Body.Bytes(), &src)
		return &src
	}
	paths := func(as context.Context) map[string]uuid.UUID {
		t.Helper()
		rows, err := conn.QueryContext(ctx, `SELECT original_path, source_id FROM assets WHERE uploaded_by = $1`, auth.UserID(as))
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

	ann, bob := user("ann"), user("bob")
	home := filepath.Join(people, "ann", "Photos")
	put(filepath.Join(home, "2025", "a.jpg"), "a")
	put(filepath.Join(home, "2025", "notes.txt"), "notes")
	put(filepath.Join(home, "b.mp4"), strings.Repeat("b", 3<<20))
	put(filepath.Join(people, "bob", "Photos", "secret.jpg"), "secret")
	put(filepath.Join(disk, "2026", "c.jpg"), "c")
	put(filepath.Join(data, "thumbs", "x.jpg"), "thumb")
	put(filepath.Join(pool, "d.jpg"), "d")
	s.ensureHomes(ctx)
	// 整个系统盘：里面有自己的「照片」也能加，别人的不会进来，自己的不会导两遍
	whole := call(ann, "POST", "/api/sources", `{"path":"`+disk+`"}`, 201)
	call(ann, "POST", "/api/sources", `{"path":"`+filepath.Join(disk, "2026")+`"}`, 409)
	call(ann, "POST", "/api/sources", `{"path":"`+disk+`"}`, 409)
	// 整个存储：相册自己的缩略图不算
	store := call(ann, "POST", "/api/sources", `{"path":"`+pool+`"}`, 201)
	call(ann, "POST", "/api/sources", `{"path":"`+filepath.Join(data, "thumbs")+`"}`, 403)
	s.scanAllSources(ctx)
	list, err := s.store.ListSources(ctx, auth.UserID(ann))
	if err != nil || len(list) != 3 || !list[0].Auto {
		t.Fatal(list, err)
	}
	auto := list[0].ID
	want := map[string]uuid.UUID{"disk/people/ann/Photos/2025/a.jpg": auto, "disk/people/ann/Photos/b.mp4": auto, "disk/2026/c.jpg": whole.ID, "pool/d.jpg": store.ID}
	same := func(as context.Context, want map[string]uuid.UUID) {
		t.Helper()
		got := paths(as)
		for p, id := range want {
			if got[p] != id {
				t.Errorf("%s 在来源 %s 下，应该是 %s", p, got[p], id)
			}
			if _, err := os.Stat(filepath.Join(root, p)); err != nil {
				t.Error(err)
			}
		}
		if len(got) != len(want) {
			t.Error("照片不对", got)
		}
	}
	same(ann, want)

	// 移不了的几种情况
	move := "/api/sources/" + auto.String() + "/move"
	for body, code := range map[string]int{
		filepath.Join(people, "ann"): 409, home: 409, data: 403, filepath.Join(root, "none"): 400,
	} {
		call(ann, "POST", move, `{"path":"`+body+`"}`, code)
	}
	call(bob, "POST", move, `{"path":"`+pool+`"}`, 404)
	put(filepath.Join(pool, "full", "Photos", "x.jpg"), "x")
	call(ann, "POST", move, `{"path":"`+filepath.Join(pool, "full")+`"}`, 409)
	call(ann, "DELETE", move, "", 409)
	fixed = "不能搬"
	call(ann, "POST", move, `{"path":"`+pool+`"}`, 409)
	fixed = ""
	os.RemoveAll(filepath.Join(pool, "full"))

	// 搬到 pool：新位置马上生效，文件、路径、修改时间都跟着走，老的删干净
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.Local)
	if err := os.Chtimes(filepath.Join(home, "2025", "a.jpg"), old, old); err != nil {
		t.Fatal(err)
	}
	// 上次搬到一半留下的：新的已经在了，路径没改
	src := call(ann, "POST", move, `{"path":"`+pool+`"}`, 200)
	if src.HostPath != filepath.Join(pool, "Photos") || src.Move == nil || src.Move.From != home {
		t.Fatal(src)
	}
	put(filepath.Join(pool, "Photos", "b.mp4"), strings.Repeat("b", 3<<20))
	put(filepath.Join(pool, "Photos", "2025", "a.jpg"), "Z")                 // 重名、内容不一样：不覆盖
	part := filepath.Join(pool, "Photos", "2025", movePart+uuid.NewString()) // 上次断电留下的半个文件
	put(part, "half")
	if h, err := s.ensureHome(ctx, auth.UserID(ann)); err != nil || h.Dir != filepath.Join(pool, "Photos") {
		t.Error("上传没有跟着换位置", h, err)
	}
	call(ann, "DELETE", "/api/sources/"+auto.String(), "", 409)
	s.runMove(ctx, src)
	s.scanAllSources(ctx)
	want = map[string]uuid.UUID{"pool/Photos/2025/a.jpg": auto, "pool/Photos/2025/a-1.jpg": auto, "pool/Photos/b.mp4": auto, "disk/2026/c.jpg": whole.ID, "pool/d.jpg": store.ID}
	same(ann, want)
	if st, err := os.Stat(filepath.Join(pool, "Photos", "2025", "a-1.jpg")); err != nil || !st.ModTime().Equal(old) || st.Mode().Perm() != 0o640 {
		t.Error("修改时间或权限变了", st, err)
	}
	if _, err := os.Stat(filepath.Join(pool, "Photos", "2025", "notes.txt")); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(part); err == nil {
		t.Error("半个文件还在")
	}
	if _, err := os.Stat(home); err == nil {
		t.Error("老的文件夹还在")
	}
	if list, _ = s.store.ListSources(ctx, auth.UserID(ann)); len(list) != 3 || list[0].Move != nil || list[0].LastError != "" {
		t.Error(list)
	}
	s.ensureHomes(ctx)
	if _, err := os.Stat(home); err == nil {
		t.Error("在老地方又建了一个")
	}

	// 停下：没搬的留在老地方，成为单独的来源；继续扫描不会多出来
	src = call(ann, "POST", move, `{"path":"`+filepath.Join(disk, "2026")+`"}`, 200)
	if n, err := s.moveFile(ctx, filepath.Join(pool, "Photos", "b.mp4"), src.Path, "b.mp4", -1, -1, func(int64) {}); n != 3<<20 || err != nil {
		t.Fatal(n, err)
	}
	if src = call(ann, "PATCH", "/api/sources/"+auto.String(), `{"move_paused":true}`, 200); !src.Move.Paused {
		t.Error("没有暂停")
	}
	s.runMove(ctx, src) // 暂停了就不搬
	call(ann, "DELETE", move, "", 200)
	s.scanAllSources(ctx)
	list, _ = s.store.ListSources(ctx, auth.UserID(ann))
	if len(list) != 4 || list[3].Auto || list[3].Photos != 2 {
		t.Fatal(list)
	}
	want = map[string]uuid.UUID{"disk/2026/Photos/b.mp4": auto, "pool/Photos/2025/a.jpg": list[3].ID, "pool/Photos/2025/a-1.jpg": list[3].ID, "disk/2026/c.jpg": whole.ID, "pool/d.jpg": store.ID}
	same(ann, want)

	// 新位置的盘掉了：停下写明原因，不会在挂载点下面新建
	src = call(ann, "POST", move, `{"path":"`+pool+`/x"}`, 400)
	if err := os.Mkdir(filepath.Join(pool, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	src = call(ann, "POST", move, `{"path":"`+pool+`/x"}`, 200)
	if err := os.Rename(filepath.Join(pool, "x"), filepath.Join(pool, "y")); err != nil {
		t.Fatal(err)
	}
	s.runMove(ctx, src)
	if src, _ = s.store.GetSource(ctx, auth.UserID(ann), auto); src.Move == nil || !src.Move.Paused || src.Move.Error != errMoveAway.Error() {
		t.Error(src.Move)
	}
	if _, err := os.Stat(filepath.Join(pool, "x")); err == nil {
		t.Error("在挂载点下面新建了文件夹")
	}
	if err := os.Rename(filepath.Join(pool, "y"), filepath.Join(pool, "x")); err != nil {
		t.Fatal(err)
	}
	src = call(ann, "PATCH", "/api/sources/"+auto.String(), `{"move_paused":false}`, 200)
	s.runMove(ctx, src)

	// 别的成员也在用：不能搬
	call(bob, "POST", "/api/sources", `{"path":"`+filepath.Join(disk, "2026")+`"}`, 201)
	s.scanAllSources(ctx)
	call(ann, "POST", "/api/sources/"+whole.ID.String()+"/move", `{"path":"`+pool+`"}`, 409)

	// 在「文件」里改了文件夹名：照片跟着走，不是多一份也不是打不开
	if err := os.Rename(filepath.Join(pool, "x", "Photos", "b.mp4"), filepath.Join(pool, "x", "Photos", "renamed.mp4")); err != nil {
		t.Fatal(err)
	}
	s.scanAllSources(ctx)
	if got := paths(ann); got["pool/x/Photos/renamed.mp4"] != auto || len(got) != 5 {
		t.Error(got)
	}
}

// 中途取消复制不留下东西
func TestCopyOverStops(t *testing.T) {
	dir := t.TempDir()
	from := filepath.Join(dir, "a.mov")
	if err := os.WriteFile(from, make([]byte, 5<<20), 0o644); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(from)
	ctx, cancel := context.WithCancel(t.Context())
	out := filepath.Join(dir, "out")
	_ = os.Mkdir(out, 0o755)
	if _, err := copyOver(ctx, from, filepath.Join(out, "a.mov"), st, -1, -1, func(int64) { cancel() }); err == nil {
		t.Error("没有停")
	}
	if list, _ := os.ReadDir(out); len(list) != 0 {
		t.Error("留下了", list)
	}
	for _, want := range []string{"a.mov", "a-1.mov"} {
		name, err := copyOver(t.Context(), from, filepath.Join(out, "a.mov"), st, -1, -1, func(int64) {})
		if err != nil || filepath.Base(name) != want {
			t.Error(name, err)
		}
	}
}
