-- +goose Up
-- 扫到这个文件时它在哪个挂载点下面（/host/mnt/pool1……）。文件不见了时用来分清是被删了，还是盘没有挂上（见 gone.go）；
-- NULL 是以前扫到的，还不知道
ALTER TABLE library_files ADD COLUMN mount TEXT;

-- +goose Down
ALTER TABLE library_files DROP COLUMN mount;
