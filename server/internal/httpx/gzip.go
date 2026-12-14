package httpx

import (
	"bufio"
	"compress/gzip"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
)

// Gzip 压缩文字类的回答（JSON、网页、JS、CSS、SVG）：照片多了，时间线、地图的 JSON 有好几 MB，压缩后只剩三分之一，
// 手机流量、外网访问快很多。照片、视频本来就是压缩过的，原样发（也不影响视频拖动用的 Range）。
// 浏览器没说支持 gzip、已经压缩过的、HEAD 请求、分片上传都不管
func Gzip(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") ||
			strings.HasPrefix(r.URL.Path, "/api/uploads/") {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Add("Vary", "Accept-Encoding")
		gw := &gzipWriter{ResponseWriter: w}
		defer gw.close()
		next.ServeHTTP(gw, r)
	})
}

// compressible 是值得压缩的内容类型
func compressible(contentType string) bool {
	t, _, _ := strings.Cut(contentType, ";")
	t = strings.TrimSpace(strings.ToLower(t))
	return strings.HasPrefix(t, "text/") || t == "application/json" || t == "application/javascript" ||
		t == "image/svg+xml" || t == "application/manifest+json"
}

var gzipPool = sync.Pool{New: func() any { w, _ := gzip.NewWriterLevel(io.Discard, gzip.DefaultCompression); return w }}

// minGzipBytes 太小的回答不压缩：省不了几个字节，还多花时间
const minGzipBytes = 1024

type gzipWriter struct {
	http.ResponseWriter
	decided bool // 已经决定压不压
	gz      *gzip.Writer
	status  int
	buf     []byte // 决定之前先攒着，攒够 minGzipBytes 或者结束时再决定
}

func (w *gzipWriter) WriteHeader(status int) {
	if w.decided || w.status != 0 {
		if w.decided {
			w.ResponseWriter.WriteHeader(status)
		}
		return
	}
	w.status = status
	h := w.Header()
	// 没有内容、已经压缩过、不是文字类的：马上原样发
	if status < 200 || status == http.StatusNoContent || status == http.StatusNotModified ||
		h.Get("Content-Encoding") != "" || h.Get("Content-Range") != "" || !compressible(h.Get("Content-Type")) {
		w.decide(false)
	}
}

func (w *gzipWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		if w.Header().Get("Content-Type") == "" {
			w.Header().Set("Content-Type", http.DetectContentType(b))
		}
		w.WriteHeader(http.StatusOK)
	}
	if !w.decided {
		w.buf = append(w.buf, b...)
		if len(w.buf) < minGzipBytes {
			return len(b), nil
		}
		w.decide(true)
		buf := w.buf
		w.buf = nil
		if _, err := w.gz.Write(buf); err != nil {
			return 0, err
		}
		return len(b), nil
	}
	if w.gz != nil {
		return w.gz.Write(b)
	}
	return w.ResponseWriter.Write(b)
}

// decide 定下压不压，把头发出去
func (w *gzipWriter) decide(compress bool) {
	w.decided = true
	if compress {
		h := w.Header()
		h.Set("Content-Encoding", "gzip")
		h.Del("Content-Length")
		h.Del("Accept-Ranges")
		w.gz = gzipPool.Get().(*gzip.Writer)
		w.gz.Reset(w.ResponseWriter)
	}
	if w.status != 0 {
		w.ResponseWriter.WriteHeader(w.status)
	}
}

// close 在处理完以后调用：还没决定的（内容太小）原样发出去，压缩的收尾
func (w *gzipWriter) close() {
	if !w.decided {
		if w.status == 0 {
			return // 什么都没写，由 net/http 自己回 200
		}
		w.decide(false)
		if len(w.buf) > 0 {
			w.ResponseWriter.Write(w.buf)
		}
		return
	}
	if w.gz != nil {
		w.gz.Close()
		gzipPool.Put(w.gz)
		w.gz = nil
	}
}

// Flush 让边算边发的回答（例如导出、进度）照样能及时发出去
func (w *gzipWriter) Flush() {
	if !w.decided && w.status != 0 {
		w.decide(len(w.buf) >= minGzipBytes)
		if w.gz != nil {
			w.gz.Write(w.buf)
		} else {
			w.ResponseWriter.Write(w.buf)
		}
		w.buf = nil
	}
	if w.gz != nil {
		w.gz.Flush()
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Hijack 给 WebSocket 之类要接管连接的用
func (w *gzipWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := w.ResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, errors.New("hijack not supported")
}

// Unwrap 让 http.ResponseController 能拿到底层的 ResponseWriter（设置读写超时用）
func (w *gzipWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
