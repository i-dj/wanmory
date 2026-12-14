package assets

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// 照片自己没有拍摄时间时（截图、微信存下来的、网上下载的、去掉了信息的），文件名里常常写着：
// IMG_20240101_123456、Screenshot_2024-01-01-12-30-45、mmexport1700000000000（微信，毫秒时间戳）、
// 2021_09_xxx（只有年月）。猜出来的和按文件夹名猜的一样记在 guessed 里，信息栏里能还原。

var (
	// 年月日时分秒连在一起：20240101_123456、2024-01-01-12-30-45、2024-01-01 at 12.30.45（Mac 截图），后面可以跟毫秒
	reNameDateTime = regexp.MustCompile(`(?:^|[^0-9])((?:19[5-9]|20[0-9])[0-9])[-_.]?([01][0-9])[-_.]?([0-3][0-9])(?: at |[ _\-T.])?([0-2][0-9])[-_.:]?([0-5][0-9])[-_.:]?([0-5][0-9])[0-9]{0,3}(?:[^0-9]|$)`)
	// 13 位毫秒时间戳：mmexport1700000000000、wx_camera_1700000000000、1700000000000
	reNameMillis = regexp.MustCompile(`(?:^|[^0-9])(1[0-9]{12})(?:[^0-9]|$)`)
	// 年月日：前后分隔符要一样（2024-01-05、2024_01_05、2024.01.05、20240105、2024年1月5日），
	// 「2017_01-2」不算：-2 是重名时加的编号，不是 2 号；「2022_01_28th」也不算：日后面紧跟字母多半不是日期
	reNameYMD = regexp.MustCompile(`(?:^|[^0-9])((?:19[5-9]|20[0-9])[0-9])(?:-([01][0-9])-([0-3][0-9])|_([01][0-9])_([0-3][0-9])|\.([01][0-9])\.([0-3][0-9])|\s*年\s*([0-9]{1,2})\s*月\s*([0-9]{1,2})\s*[日号]?|([01][0-9])([0-3][0-9]))(?:[^0-9A-Za-z]|$)`)
)

// guessFromFileName 从文件名里找拍摄时间。exact 为 true 表示知道是哪一天（或者更精确），
// false 表示只知道年月（用这个月里的修改时间，不然用 1 号中午）。找不到、日期不对、晚于 now 时 ok 为 false
func guessFromFileName(name string, mtime, now time.Time) (t time.Time, exact, ok bool) {
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	atoi := func(s string) int { v, _ := strconv.Atoi(s); return v }
	fine := func(t time.Time) bool { return t.Year() >= 1950 && !t.After(now) }

	for _, m := range reNameDateTime.FindAllStringSubmatch(base, -1) {
		y, mo, d, h, mi, sec := atoi(m[1]), atoi(m[2]), atoi(m[3]), atoi(m[4]), atoi(m[5]), atoi(m[6])
		t := time.Date(y, time.Month(mo), d, h, mi, sec, 0, time.Local)
		if t.Month() == time.Month(mo) && t.Day() == d && t.Hour() == h && fine(t) {
			return t, true, true
		}
	}
	for _, m := range reNameMillis.FindAllStringSubmatch(base, -1) {
		ms, _ := strconv.ParseInt(m[1], 10, 64)
		t := time.UnixMilli(ms).In(time.Local)
		if t.Year() >= 2010 && fine(t) { // 2010 年以前的 13 位数多半不是时间戳
			return t, true, true
		}
	}
	for _, m := range reNameYMD.FindAllStringSubmatch(base, -1) {
		y, mo, d := atoi(m[1]), 0, 0
		for i := 2; i+1 < len(m); i += 2 { // 哪一种分隔符对上了，就是哪一对
			if m[i] != "" {
				mo, d = atoi(m[i]), atoi(m[i+1])
				break
			}
		}
		if mo < 1 || mo > 12 || d < 1 || time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC).Day() != d {
			continue
		}
		if t := periodTime(y, mo, d, mtime); fine(t) {
			return t, true, true
		}
	}
	for _, re := range []*regexp.Regexp{reYM, reYM6} {
		for _, m := range re.FindAllStringSubmatch(base, -1) {
			y, mo := atoi(m[1]), atoi(m[2])
			if mo < 1 || mo > 12 {
				continue
			}
			if t := periodTime(y, mo, 0, mtime); fine(t) {
				return t, false, true
			}
		}
	}
	return time.Time{}, false, false
}

// guessTaken 给没有拍摄时间的照片猜一个：文件名里的日期 → 文件夹名（只有照片目录里的）→ 文件名里的年月。
// 地点也按文件夹名猜。猜出来的记进 m.Guessed
func (s *Service) guessTaken(a *Asset, m *Metadata) {
	var monthOnly *time.Time
	if m.TakenAt == nil {
		if t, exact, ok := guessFromFileName(a.FileName, a.FileMtime, time.Now()); ok {
			if exact {
				m.TakenAt = &t
				m.Guessed = append(m.Guessed, EditTakenAt)
			} else {
				monthOnly = &t
			}
		}
	}
	s.guessFromFolder(a, m)
	if m.TakenAt == nil && monthOnly != nil {
		m.TakenAt = monthOnly
		m.Guessed = append(m.Guessed, EditTakenAt)
	}
}
