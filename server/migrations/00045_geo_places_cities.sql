-- +goose Up
-- 中国的地名以前常常存成了区、街道、镇（「越秀区」「龙岗区」），往上找市的那一步问得不够粗。
-- 删掉这些行，后台会按新的规则重新查（见 internal/geo），照片底下和足迹里就写市名（「广州市」）
DELETE FROM geo_places WHERE country_code = 'cn' AND city ~ '(区|街道|镇|乡)$';

-- +goose Down
SELECT 1;
