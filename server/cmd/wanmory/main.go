package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/wanmory/wanmory/server/internal/ai"
	"github.com/wanmory/wanmory/server/internal/assets"
	"github.com/wanmory/wanmory/server/internal/auth"
	"github.com/wanmory/wanmory/server/internal/clip"
	"github.com/wanmory/wanmory/server/internal/config"
	"github.com/wanmory/wanmory/server/internal/db"
	"github.com/wanmory/wanmory/server/internal/faces"
	"github.com/wanmory/wanmory/server/internal/geo"
	"github.com/wanmory/wanmory/server/internal/httpx"
	"github.com/wanmory/wanmory/server/internal/jobs"
	"github.com/wanmory/wanmory/server/internal/mdns"
	"github.com/wanmory/wanmory/server/internal/netaccess"
	"github.com/wanmory/wanmory/server/internal/perf"
	reporter "github.com/wanmory/wanmory/server/internal/report"
	"github.com/wanmory/wanmory/server/internal/settings"
	"github.com/wanmory/wanmory/server/internal/storage"
	"github.com/wanmory/wanmory/server/internal/version"
	"github.com/wanmory/wanmory/server/internal/webui"
)

// 本机 worker 的名字，写进 jobs.locked_by。
const localWorkerName = "local"

// aiWorkerName 是把任务交给 AI 服务的 worker；同时给它发几个请求跟着 AI 服务同时算几张走（见 ai.Admin.Concurrency）
const aiWorkerName = "ai"

func main() {
	// Docker 的健康检查用：镜像里没有 curl，直接用程序自己请求 /api/health
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		if err := healthcheck(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// wanmory reset-password [名字]：忘了密码时在这台机器上重置（不带名字先列出所有账号）
	if len(os.Args) > 1 && os.Args[1] == "reset-password" {
		if err := resetPassword(ctx, os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	// wanmory mdns：在局域网里报访问域名（Docker 里单独跑，见 mdns.go）
	if len(os.Args) > 1 && os.Args[1] == "mdns" {
		if err := runMDNS(ctx); err != nil {
			log.Fatal(err)
		}
		return
	}

	// wanmory purge：删除所有照片和相关数据
	if len(os.Args) > 1 && os.Args[1] == "purge" {
		if err := purge(ctx, os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}

	// wanmory organize-uploads：把以前按上传时间放的照片挪到按拍摄年月的文件夹
	if len(os.Args) > 1 && os.Args[1] == "organize-uploads" {
		if err := organizeUploads(ctx, os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}

	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	// 生成缩略图的 libvips 按文件内容挑解码器：伪装成 .jpg 的 SVG、PDF、ImageMagick 格式也会去解，
	// 这些解码器出过不少漏洞。照片、视频截图用不到它们，关掉（vipsthumbnail 是子进程，继承这个环境变量）
	if os.Getenv("VIPS_BLOCK_UNTRUSTED") == "" {
		os.Setenv("VIPS_BLOCK_UNTRUSTED", "1")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	conn, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := db.Migrate(ctx, conn); err != nil {
		return err
	}

	settingsStore := settings.NewStore(conn)
	roots := storage.Roots(cfg.StorageRoots)
	registry := newSettingsRegistry(cfg, roots)

	uploadDir := func(ctx context.Context) (string, error) {
		return settings.GetOr(ctx, settingsStore, assets.SettingUploadDir, cfg.UploadDir)
	}
	// 同时处理几个任务、AI 什么时候跑：按核数和内存自动定，设置页上能改
	perfService := perf.New(settingsStore, cfg.Workers)
	if err := perfService.Load(ctx); err != nil {
		log.Printf("perf: cannot read performance settings, using defaults: %v", err)
	}
	exif := assets.NewExifPool(perfService.MaxWorkers())
	defer exif.Close()
	assetService := assets.NewService(conn, exif, uploadDir, cfg.ThumbsDir())
	assetService.SetLibraryDir(cfg.LibraryDir) // 照片目录：挂载进来的照片定时扫描、原地导入
	// 照片来源：谁能把哪个位置当作来源。单独运行时只有管理员能加，限于允许浏览的目录，都当作只读；
	// 放在 YesNAS 里时由 YesNAS 确认读写权限（之后接上）。WANMORY_SOURCES_ANYONE=1 让任何成员都能加（只用于测试）
	sourcesAnyone := os.Getenv("WANMORY_SOURCES_ANYONE") == "1"
	assetService.SetSourceGuard(func(ctx context.Context, u *auth.User, hostPath string) (string, bool, error) {
		if !u.IsAdmin && !sourcesAnyone {
			return "", false, errors.New("只有管理员能添加照片来源")
		}
		real, err := roots.Resolve(hostPath)
		if err != nil {
			return "", false, err
		}
		return real, true, nil
	})
	worker := jobs.NewWorker(conn, localWorkerName, perfService.MaxWorkers())
	worker.SetLimit(perfService.Workers)
	perfService.SetLocalActive(worker.Active)
	assetService.RegisterJobs(worker)

	aiClient := ai.NewClient(cfg.MLURL, cfg.MLToken)
	// 设置里可以换成远程的 AI 服务、换档位（模型组合）
	aiAdmin := ai.NewAdmin(aiClient, settingsStore, cfg.MLURL, cfg.MLToken, cfg.FaceModel, cfg.ClipModel)
	if err := aiAdmin.Load(ctx); err != nil {
		log.Printf("ai: cannot read the AI service address, using the default %s: %v", cfg.MLURL, err)
	}
	models, err := aiAdmin.Models(ctx)
	if err != nil {
		log.Printf("ai: cannot read the AI tier, using the default models: %v", err)
	}
	faceService := faces.NewService(conn, aiClient, models.Face, cfg.ThumbsDir())
	aiWorker := jobs.NewWorker(conn, aiWorkerName, ai.MaxConcurrency)
	aiWorker.SetLimit(aiAdmin.Concurrency)
	aiWorker.SkipDeleted()               // 「最近删除」里的照片先不做 AI 识别，恢复了再做
	aiWorker.SetReady(aiAdmin.Ready)     // 档位是自动时，等定下用哪档再开始
	aiOff := func(jobType string) bool { // 关掉了人脸识别、图片识别时，各自的任务先留着
		faces, look := perfService.Off()
		return jobType == assets.JobFace && faces || (jobType == assets.JobClip || jobType == assets.JobOCR) && look
	}
	aiWorker.SetOff(aiOff)
	aiWorker.SetReady(perfService.AllowAI) // 空闲时 / 夜里才跑（见设置 → 性能）
	perfService.SetBlocker(func() string {
		if aiAdmin.ModelsMissing(perfService.Off()) {
			return "AI 模型还没下载，在「系统设置 → AI 设置」里下载后开始"
		}
		return ""
	})
	faceService.Off = func() bool { off, _ := perfService.Off(); return off }
	perfService.Faces = func(ctx context.Context) (perf.FaceWork, error) {
		done, left, pace, err := faceService.Work(ctx)
		return perf.FaceWork{Done: done, Left: left, Pace: pace}, err
	}
	faceService.RegisterJobs(aiWorker)

	// 语义搜索和自动分类（CLIP）：和人脸用同一个 AI 服务、同一个 worker
	clipService, err := clip.NewService(conn, aiClient, models.Clip)
	if err != nil {
		return err
	}
	// 设置里换了档位：两个服务换模型，给要重新处理的照片排上任务（新模型的向量追上来之前搜索还用旧的）
	aiAdmin.OnSwitch(func(ctx context.Context, t ai.Tier) error {
		faceService.SetModel(t.Face)
		if err := clipService.SetModel(t.Clip); err != nil {
			return err
		}
		if _, err := faceService.Backfill(ctx); err != nil {
			return err
		}
		_, err := clipService.Backfill(ctx)
		log.Printf("ai: tier changed to face %s, smart search %s; reprocessing all photos", t.Face, t.Clip)
		return err
	}, func(ctx context.Context) (map[string][2]int, error) {
		fd, ft, err := faceService.Progress(ctx)
		if err != nil {
			return nil, err
		}
		cd, ct, err := clipService.Progress(ctx)
		return map[string][2]int{"face": {fd, ft}, "clip": {cd, ct}}, err
	})
	clipService.RegisterJobs(aiWorker)
	go aiAdmin.Watch(ctx) // 问 AI 服务同时算几张、硬件（档位自动时据此换档），要在 OnSwitch 之后
	var categories []assets.SearchCategory
	for _, c := range clip.Categories() {
		categories = append(categories, assets.SearchCategory{Key: c.Key, Label: c.Label})
	}
	assetService.SetSearch(clipService.Search, categories, clipService.Model)
	assetService.SetAesthetic(clipService.AestheticVector)
	if n, err := clipService.Backfill(ctx); err != nil {
		log.Printf("clip: cannot queue embedding and text recognition for existing photos: %v", err)
	} else if n > 0 {
		log.Printf("clip: queued %d embedding and text recognition jobs for existing photos", n)
	}
	go clipService.RetagStale(ctx)
	if n, err := faceService.Backfill(ctx); err != nil {
		log.Printf("faces: cannot queue face recognition for existing photos: %v", err)
	} else if n > 0 {
		log.Printf("faces: queued face recognition for %d existing photos", n)
	}
	go faceService.Watch(ctx)
	// 还没归人物的脸按现在的门槛重新归一遍；门槛和上次整理时不一样（改过、或刚升级）先拆掉不够数的人物
	go faceService.ApplyMinPhotos(ctx, false)
	registry.OnChange(faces.SettingMinPhotos, func(context.Context) {
		go faceService.ApplyMinPhotos(ctx, true) // 用服务的 ctx：保存请求结束了也接着整理
	})

	// 照片拍摄地点的城市名：后台查好存进库里；设置里关了在线地图就不查
	geoService := geo.NewService(conn, func(ctx context.Context) bool {
		v, err := settings.GetOr(ctx, settingsStore, "maps.online", "on")
		return err == nil && v != "off"
	})
	go geoService.Run(ctx)
	go assetService.BackfillBlur(ctx) // 以前传的照片补上占位小图
	// 放在 YesNAS 里：谁能读哪个文件夹由 YesNAS 确认（它只认本机直连），宿主机的 /mnt 以只读挂进容器
	if hostURL := os.Getenv("WANMORY_HOST_URL"); hostURL != "" {
		mounts, err := assets.ParseMounts(os.Getenv("WANMORY_HOST_MOUNTS"))
		if err != nil {
			return err
		}
		assetService.SetHostAccess(assets.NewYesNASChecker(hostURL, os.Getenv("WANMORY_IMPORT_TOKEN")), mounts)
		assetService.SetHomeFinder(assets.NewYesNASHome(hostURL, os.Getenv("WANMORY_IMPORT_TOKEN"))) // 上传的照片存进成员自己的「照片」文件夹（assets/devices.go）
	}
	go assetService.RunHiddenSync(ctx) // 私有智能相册「同时隐藏」跟上条件
	go assetService.RunLibrary(ctx)    // 照片目录：启动后扫一遍，之后每 15 分钟扫一遍
	go assetService.RunMoves(ctx)      // 照片来源移动位置：接着搬上次没搬完的
	go assetService.RunSources(ctx)    // 照片来源：启动后扫一遍，之后每 15 分钟扫一遍

	// 家庭账号：没登录的 /api 请求一律拦下（见 internal/auth）
	authService := auth.NewService(conn)
	authService.SetImportToken(os.Getenv("WANMORY_IMPORT_TOKEN")) // 空的就不开 YesNAS 代人上传（auth/importer.go）
	if hostURL, id, secret := os.Getenv("WANMORY_HOST_URL"), os.Getenv("WANMORY_SSO_CLIENT_ID"), os.Getenv("WANMORY_SSO_CLIENT_SECRET"); hostURL != "" && id != "" && secret != "" {
		if err := authService.SeedHostSSO(ctx, hostURL, id, secret); err != nil {
			return fmt.Errorf("single sign-on from YesNAS: %w", err)
		}
	}
	authService.SetAvatarDir(filepath.Join(cfg.DataDir, "avatars"))
	authService.SetGuest(func(ctx context.Context) bool { // 访客模式：没登录也能只读浏览共享的照片
		v, err := settings.GetOr(ctx, settingsStore, auth.SettingGuest, "off")
		return err == nil && v == "on"
	})

	// 访问域名（设置里改，.local 结尾）：局域网里报这个名字。
	// Docker 里相册在内部网络，收不到局域网组播，由单独的 mdns 服务报名字（WANMORY_MDNS=off 关掉这里的）
	netService := netaccess.New(cfg.Addr, func(ctx context.Context) string {
		// 以前存的不是 .local 结尾的（那时还允许）不能用，先用默认的，设置页上会提示改
		domain, _ := settings.GetOr(ctx, settingsStore, netaccess.SettingDomain, netaccess.InitialDomain())
		if d, err := netaccess.CheckDomain(domain); err == nil {
			return d
		}
		return netaccess.DefaultDomain
	})
	go netService.Run(ctx)
	auth.AddPublic(netaccess.PublicPaths...)
	if os.Getenv("WANMORY_MDNS") != "off" {
		go func() {
			if err := mdns.Run(ctx, netService.Domain); err != nil {
				log.Printf("mdns: cannot announce the name on the local network: %v", err)
			}
		}()
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})
	authService.Routes(mux)
	settings.NewHandler(settingsStore, registry).Routes(mux)
	aiAdmin.Routes(mux)
	perfService.Routes(mux)
	// 版本号、有没有新版本（设置 → 系统更新，先问发布中心 up.yuzbit.com，再问官网 wanmory.com，问不到再问 GitHub）。WANMORY_UPDATE_REPO 设成空的就不检查
	updateRepo, ok := os.LookupEnv("WANMORY_UPDATE_REPO")
	if !ok {
		updateRepo = version.DefaultRepo
	}
	updates := version.NewUpdates(updateRepo)
	device := updateDevice(settingsStore)
	updates.SetDevice(device) // 带上这台的随机编号，发布中心统计各版本在用的数量
	// 报给发布中心：启动和在线、服务器出错、任务失败、网页上的问题和用户反馈（internal/report）
	reports := reporter.New(filepath.Join(cfg.DataDir, "reports.json"), device)
	reports.Routes(mux)
	go reports.Run(ctx)
	go reports.Hello(ctx)
	jobs.OnFailed = func(jobType string, err error) {
		reports.Add(reporter.Feedback{Kind: "error", Message: "job " + jobType + " failed: " + err.Error()})
	}
	updates.Routes(mux)
	storage.NewHandler(roots).Routes(mux)
	jobs.NewHandler(conn, aiOff).Routes(mux)
	assetService.Routes(mux)
	faceService.Routes(mux)
	geoService.Routes(mux)
	netService.Routes(mux)
	tusDir := filepath.Join(cfg.DataDir, "tus") // 还没传完的分片上传
	uploads, err := assetService.UploadHandler(tusDir)
	if err != nil {
		return err
	}
	mux.Handle(assets.UploadsPath, uploads)
	go assets.CleanStaleUploads(ctx, tusDir)
	mux.Handle("/", webui.Handler()) // 其他路径都是前端页面

	srv := &http.Server{Addr: cfg.Addr, Handler: httpx.SecureHeaders(httpx.Gzip(perfService.Track(authService.Middleware(reports.Watch(mux))))), ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout: 2 * time.Minute} // 空闲的长连接两分钟后关掉，慢慢耗着不放的连接占不满服务器

	workerDone := make(chan struct{})
	go func() {
		worker.Run(ctx)
		close(workerDone)
	}()
	aiDone := make(chan struct{})
	go func() {
		aiWorker.Run(ctx)
		close(aiDone)
	}()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(shutdownCtx)
	}()

	log.Printf("wanmory %s listening on %s, %d workers, browsable folders %v, AI service %s",
		version.Version, cfg.Addr, perfService.Workers(), cfg.StorageRoots, cfg.MLURL)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	log.Println("waiting for running jobs to finish…")
	<-workerDone
	<-aiDone
	return nil
}

func healthcheck() error {
	addr := os.Getenv("WANMORY_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	client := http.Client{Timeout: 3 * time.Second}
	res, err := client.Get("http://" + addr + "/api/health")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("health check returned %d", res.StatusCode)
	}
	return nil
}
