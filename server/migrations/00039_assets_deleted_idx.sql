-- +goose Up
-- 「最近删除」按删除时间排：以前没有索引，删了的照片多了（几万张）每次打开都要全部排一遍，要好几秒
CREATE INDEX assets_deleted_idx ON assets (deleted_at DESC, id DESC) WHERE deleted_at IS NOT NULL;

-- +goose Down
DROP INDEX assets_deleted_idx;
