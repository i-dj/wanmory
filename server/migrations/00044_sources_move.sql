-- +goose Up
-- 移动位置：来源的文件夹整个搬到别处（见 assets/move.go）。开始时 path、host_path 就改成新位置，
-- move_from 是还没搬空的老位置，搬完清空；home_moved 是成员的「照片」文件夹不在 YesNAS 给的老地方了，以这里记的为准
ALTER TABLE sources
  ADD COLUMN home_moved  BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN move_from   TEXT,
  ADD COLUMN move_from_host TEXT NOT NULL DEFAULT '',
  ADD COLUMN move_paused BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN move_error  TEXT NOT NULL DEFAULT '',
  ADD COLUMN move_files  BIGINT NOT NULL DEFAULT 0,
  ADD COLUMN move_files_total BIGINT NOT NULL DEFAULT 0,
  ADD COLUMN move_bytes  BIGINT NOT NULL DEFAULT 0,
  ADD COLUMN move_bytes_total BIGINT NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE sources
  DROP COLUMN home_moved, DROP COLUMN move_from, DROP COLUMN move_from_host, DROP COLUMN move_paused, DROP COLUMN move_error,
  DROP COLUMN move_files, DROP COLUMN move_files_total, DROP COLUMN move_bytes, DROP COLUMN move_bytes_total;
