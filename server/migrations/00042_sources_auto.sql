-- +goose Up
-- auto：相册自动登记的来源（成员在 NAS 上的「照片」文件夹），不能移除，只能暂停；手机备份存在它里面
ALTER TABLE sources ADD COLUMN auto BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE sources DROP COLUMN auto;
