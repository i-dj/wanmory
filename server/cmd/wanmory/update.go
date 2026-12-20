package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log"

	"github.com/wanmory/wanmory/server/internal/settings"
)

// 检查更新时带上这台相册的随机编号，发布中心才会记下它在用哪个版本（还有大概在哪个城市）。
// 编号第一次用时生成，存在 settings 表里
const settingUpdateDevice = "update.device"

// updateDevice 返回这台相册的编号；存不下时返回空的（这次就不带）
func updateDevice(store *settings.Store) func(context.Context) string {
	return func(ctx context.Context) string {
		id, err := settings.GetOr(ctx, store, settingUpdateDevice, "")
		if err != nil || id != "" {
			return id
		}
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		id = hex.EncodeToString(b)
		if err := store.Set(ctx, settingUpdateDevice, id, nil); err != nil {
			log.Printf("update: cannot save the device id: %v", err)
			return ""
		}
		return id
	}
}
