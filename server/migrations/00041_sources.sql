-- +goose Up
-- 照片来源：每个人添加的文件夹（我的文件里的、共享盘里的……），相册扫描它、原地导入（不复制）。
-- 照片归来源的主人（assets.uploaded_by），所以「默认只有主人看得到、分享才能看」的规则原样适用。
-- 同一个文件夹可以被多个人添加：每人各有一份照片记录，收藏、星级、相册、隐藏都是各人自己的
CREATE TABLE sources (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  owner_id     UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  path         TEXT NOT NULL,               -- 容器里的绝对路径
  host_path    TEXT NOT NULL DEFAULT '',    -- 在 YesNAS 里选的路径，显示和复查权限用
  label        TEXT NOT NULL,
  enabled      BOOLEAN NOT NULL DEFAULT true,
  read_only    BOOLEAN NOT NULL DEFAULT true,
  last_scan_at TIMESTAMPTZ,
  last_error   TEXT NOT NULL DEFAULT '',
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (owner_id, path)
);

ALTER TABLE assets ADD COLUMN source_id UUID REFERENCES sources (id) ON DELETE SET NULL;
CREATE INDEX assets_source_idx ON assets (source_id) WHERE source_id IS NOT NULL;

-- 原来路径全库唯一；现在同一个文件可以在不同人名下各有一条（同一个人名下仍然唯一）
ALTER TABLE assets DROP CONSTRAINT assets_original_path_key;
CREATE UNIQUE INDEX assets_owner_path_idx ON assets (original_path, uploaded_by) NULLS NOT DISTINCT;

-- 扫到过的文件按来源记：一个来源里每个文件只导入一次（source_id 为空的是老的全局照片目录）
ALTER TABLE library_files ADD COLUMN source_id UUID REFERENCES sources (id) ON DELETE CASCADE;
ALTER TABLE library_files DROP CONSTRAINT library_files_pkey;
CREATE UNIQUE INDEX library_files_source_path_idx ON library_files (source_id, path) NULLS NOT DISTINCT;

-- +goose Down
DROP INDEX library_files_source_path_idx;
DELETE FROM library_files WHERE source_id IS NOT NULL;
ALTER TABLE library_files DROP COLUMN source_id;
ALTER TABLE library_files ADD PRIMARY KEY (path);
DROP INDEX assets_owner_path_idx;
ALTER TABLE assets ADD CONSTRAINT assets_original_path_key UNIQUE (original_path);
DROP INDEX assets_source_idx;
ALTER TABLE assets DROP COLUMN source_id;
DROP TABLE sources;
