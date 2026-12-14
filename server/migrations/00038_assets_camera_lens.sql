-- +goose Up
-- 相机型号、镜头单独存一列（由数据库从 exif 里自动算，和 exif 永远一致）：搜索框列相机、镜头，智能相册按相机筛选
-- 以前每次都要把每张照片几 KB 的 exif 解开再取，十万张要一秒多；单独一列只要几十毫秒
ALTER TABLE assets
	ADD COLUMN camera TEXT GENERATED ALWAYS AS (exif->>'Model') STORED,
	ADD COLUMN lens TEXT GENERATED ALWAYS AS (COALESCE(exif->>'LensModel', exif->>'Lens')) STORED;

-- +goose Down
ALTER TABLE assets DROP COLUMN camera, DROP COLUMN lens;
