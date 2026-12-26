package assets

import (
	"os"
	"syscall"
	"time"
)

// born 是文件创建的时间（开发时用）
func born(path string) time.Time {
	st, err := os.Lstat(path)
	if err != nil {
		return time.Time{}
	}
	s, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return time.Time{}
	}
	return time.Unix(s.Birthtimespec.Unix())
}
