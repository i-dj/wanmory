-- +goose Up
-- blur：一张 20 像素的小图（WebP，base64），跟着照片列表一起发给网页：清晰的缩略图下载好之前先模糊地铺着，不是一块灰
-- 空字符串表示试过、做不出来，不再重试
ALTER TABLE assets ADD COLUMN blur TEXT;

-- +goose Down
ALTER TABLE assets DROP COLUMN blur;
