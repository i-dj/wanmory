package assets

import (
	"strconv"
	"testing"
	"time"
)

func TestGuessFromFileName(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.Local)
	mtime := time.Date(2026, 11, 20, 9, 0, 0, 0, time.Local) // 导入那天，不在文件名写的时间段里
	ms := time.Date(2023, 11, 14, 22, 13, 20, 0, time.Local)
	cases := []struct {
		name  string
		want  string // "2006-01-02 15:04:05"，空的是猜不出来
		exact bool
	}{
		{"IMG_20240101_123456.jpg", "2024-01-01 12:34:56", true},
		{"PXL_20230705_081530123.jpg", "2023-07-05 08:15:30", true},
		{"Screenshot_2024-03-08-21-05-09.png", "2024-03-08 21:05:09", true},
		{"Screenshot 2024-03-08 at 21.05.09.png", "2024-03-08 21:05:09", true},
		{"mmexport" + strconv.FormatInt(ms.UnixMilli(), 10) + ".jpg", ms.Format("2006-01-02 15:04:05"), true},
		{"2021_02_firefly_dover_20210923_3_jpg-3.jpg", "2021-09-23 12:00:00", true},
		{"那英_2021_09_1920x1080-2.jpg", "2021-09-01 12:00:00", false},
		{"2026_01_83rd_Annual_Golden_Globe_Awards_January_11-2.jpg", "2026-01-01 12:00:00", false},
		{"刘德华_2025_13_2624x3299-2.jpg", "", false}, // 13 不是月份
		{"Anne Hathaway-23-3.jpg", "", false},
		{"IMG_0001.jpg", "", false},
		{"IMG_20270101_120000.jpg", "", false}, // 比现在晚
		{"018FF55D-B146-4B0B-A1F1-952C617D0CBE_1_105_c.jpeg", "", false},
		{"2017_01_Billie_Eilish_Los_Angeles_2017_01-2.jpg", "2017-01-01 12:00:00", false}, // -2 是重名编号
		{"2022_01_28th_Annual_Screen_Actors_Guild_Awards-1.jpg", "2022-01-01 12:00:00", false},
		{"微信图片_2024年5月3日.jpg", "2024-05-03 12:00:00", true},
		{"2024.05.03 海边.jpg", "2024-05-03 12:00:00", true},
		{"2019_02_WE_Day_California_2019_On_Stage_April_25-2.jpg", "2019-02-01 12:00:00", false},
	}
	for _, c := range cases {
		got, exact, ok := guessFromFileName(c.name, mtime, now)
		if c.want == "" {
			if ok {
				t.Errorf("%s: guessed %v, want nothing", c.name, got)
			}
			continue
		}
		if !ok || got.Format("2006-01-02 15:04:05") != c.want || exact != c.exact {
			t.Errorf("%s: got %v exact=%v ok=%v, want %s exact=%v", c.name, got, exact, ok, c.want, c.exact)
		}
	}
}

func TestGuessFromFileNameUsesMtimeInMonth(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.Local)
	mtime := time.Date(2021, 9, 17, 18, 30, 0, 0, time.Local)
	got, _, ok := guessFromFileName("那英_2021_09_1920x1080.jpg", mtime, now)
	if !ok || !got.Equal(mtime) {
		t.Errorf("got %v, want the modification time %v", got, mtime)
	}
}

func TestUploadFolder(t *testing.T) {
	uploaded := time.Date(2026, 11, 3, 10, 0, 0, 0, time.Local)
	taken := time.Date(2025, 6, 30, 23, 30, 0, 0, time.UTC)
	plus8 := "+08:00"
	if got := uploadFolder(&taken, &plus8, uploaded); got != "2025/2025-07" {
		t.Errorf("with offset: got %s", got) // 北京时间已经是 7 月 1 日
	}
	minus7 := "-07:00"
	if got := uploadFolder(&taken, &minus7, uploaded); got != "2025/2025-06" {
		t.Errorf("with offset: got %s", got)
	}
	if got := uploadFolder(nil, nil, uploaded); got != "undated/2026-11" {
		t.Errorf("undated: got %s", got)
	}
}
