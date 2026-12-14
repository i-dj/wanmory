package main

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/wanmory/wanmory/server/internal/assets"
	"github.com/wanmory/wanmory/server/internal/config"
	"github.com/wanmory/wanmory/server/internal/db"
	"github.com/wanmory/wanmory/server/internal/settings"
)

// organizeUploads 是 `wanmory organize-uploads` 子命令：把以前按上传时间放的照片（upload/2026/11/）
// 挪到按拍摄年月的文件夹（upload/2025/2025-06/，没有拍摄时间的 upload/undated/2026-11/），见 assets/organize.go。
//
//	wanmory organize-uploads              只列出要挪的文件和数据库里没有记录的文件，不动任何东西
//	wanmory organize-uploads --apply      挪文件，记录写进 <数据目录>/organize-uploads/moved-*.tsv
//	wanmory organize-uploads --undo FILE  按记录把文件挪回去
//
// 服务可以开着：刚上传、还在 incoming/ 里的照片不碰，挪的时候数据库里的路径一直打得开。
func organizeUploads(ctx context.Context, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	conn, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer conn.Close()
	uploadDir, err := settings.GetOr(ctx, settings.NewStore(conn), assets.SettingUploadDir, cfg.UploadDir)
	if err != nil {
		return err
	}
	if uploadDir, err = filepath.Abs(uploadDir); err != nil {
		return err
	}
	reportDir := filepath.Join(cfg.DataDir, "organize-uploads")
	if err := os.MkdirAll(reportDir, 0o755); err != nil {
		return err
	}
	stamp := time.Now().Format("20060102-150405")

	if len(args) == 2 && args[0] == "--undo" {
		n, failed, err := assets.UndoUploadMoves(ctx, conn, uploadDir, args[1])
		fmt.Printf("Moved %d files back.\n", n)
		printFailed(failed)
		return err
	}
	apply := len(args) == 1 && args[0] == "--apply"
	if len(args) > 0 && !apply {
		return errors.New("usage: wanmory organize-uploads [--apply | --undo FILE]")
	}

	fmt.Printf("Upload folder: %s\n", uploadDir)
	moves, err := assets.PlanUploadMoves(ctx, conn, uploadDir)
	if err != nil {
		return err
	}
	if !apply {
		return report(ctx, conn, uploadDir, reportDir, stamp, moves)
	}

	if len(moves) == 0 {
		fmt.Println("Every photo is already in the right folder.")
		return nil
	}
	logPath := filepath.Join(reportDir, "moved-"+stamp+".tsv")
	f, err := os.Create(logPath)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	fmt.Printf("Moving %d files. To move them back: wanmory organize-uploads --undo %s\n", len(moves), logPath)
	n, failed, err := assets.ApplyUploadMoves(ctx, conn, uploadDir, moves, w, func(done int) {
		fmt.Printf("  %d / %d\n", done, len(moves))
	})
	fmt.Printf("Done: %d files moved or dated.\n", n)
	printFailed(failed)
	return err
}

// report 写出计划和没有记录的文件两张表，并打印汇总
func report(ctx context.Context, conn *sql.DB, uploadDir, reportDir, stamp string, moves []assets.UploadMove) error {
	planPath := filepath.Join(reportDir, "plan-"+stamp+".tsv")
	var b strings.Builder
	b.WriteString("id\tin_trash\tguessed_taken_at\tfrom\tto_folder\n")
	folders := map[string]int{}
	trash, guessed := 0, 0
	for _, m := range moves {
		rel, _ := filepath.Rel(uploadDir, m.Dir)
		top := strings.SplitN(filepath.ToSlash(rel), "/", 2)[0]
		folders[top]++
		g := ""
		if m.Guessed != nil {
			g = m.Guessed.Format("2006-01-02 15:04")
			guessed++
		}
		if m.Deleted {
			trash++
		}
		fmt.Fprintf(&b, "%s\t%t\t%s\t%s\t%s\n", m.ID, m.Deleted, g, m.From, rel)
	}
	if err := os.WriteFile(planPath, []byte(b.String()), 0o644); err != nil {
		return err
	}
	fmt.Printf("%d files would move (%d of them in Recently Deleted); %d photos get a date from their file name.\n",
		len(moves), trash, guessed)
	tops := make([]string, 0, len(folders))
	for k := range folders {
		tops = append(tops, k)
	}
	sort.Strings(tops)
	for _, k := range tops {
		fmt.Printf("  %-10s %d\n", k+"/", folders[k])
	}
	fmt.Printf("Plan: %s\n", planPath)

	orphans, err := assets.FindOrphans(ctx, conn, uploadDir)
	if err != nil {
		return err
	}
	orphanPath := filepath.Join(reportDir, "orphans-"+stamp+".tsv")
	b.Reset()
	b.WriteString("path\tsize\tsame_as_photo\n")
	dup := 0
	var size int64
	for _, o := range orphans {
		same := ""
		if o.Duplicate != nil {
			same = o.Duplicate.String()
			dup++
		}
		size += o.Size
		fmt.Fprintf(&b, "%s\t%d\t%s\n", o.Path, o.Size, same)
	}
	if err := os.WriteFile(orphanPath, []byte(b.String()), 0o644); err != nil {
		return err
	}
	fmt.Printf("%d files have no photo record (%.1f MB); %d of them are copies of a photo in the library. They are left alone.\n",
		len(orphans), float64(size)/1e6, dup)
	fmt.Printf("List: %s\n", orphanPath)
	fmt.Println("Nothing was changed. Run with --apply to move the files.")
	return nil
}

func printFailed(failed []string) {
	for _, f := range failed {
		fmt.Printf("Failed: %s\n", f)
	}
}
