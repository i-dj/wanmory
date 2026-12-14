-- +goose Up
-- 用 YesNAS 这类单点登录（OpenID Connect）登录的人：对方的发行者地址 + 用户编号（sub，改名也不变）对应万象的哪个成员。
-- 第一次登录时按名字找到同名成员（或者新建一个）记下来，以后只按编号找（见 auth 包的 sso.go）
CREATE TABLE user_sso (
  issuer     TEXT NOT NULL,
  subject    TEXT NOT NULL,
  user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (issuer, subject)
);
CREATE INDEX user_sso_user_idx ON user_sso (user_id);

-- +goose Down
DROP TABLE user_sso;
