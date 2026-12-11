-- 访问统计：按 路径 × HTTP 状态类别 × 小时 聚合的请求计数。
-- 由 API 进程的统计中间件异步写入，用于根路径 / 的统计页面。
CREATE TABLE IF NOT EXISTS request_stat (
  hour timestamptz NOT NULL,
  path varchar(200) NOT NULL,
  status_class smallint NOT NULL,
  requests bigint NOT NULL DEFAULT 0,
  total_ms bigint NOT NULL DEFAULT 0,
  PRIMARY KEY (hour, path, status_class)
);
CREATE INDEX IF NOT EXISTS idx_request_stat_hour ON request_stat(hour);

-- 最近请求明细：仅保留最新若干条，供统计页面展示。
CREATE TABLE IF NOT EXISTS recent_request (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  request_time timestamptz NOT NULL DEFAULT now(),
  method varchar(10) NOT NULL,
  path varchar(200) NOT NULL,
  status int NOT NULL,
  duration_ms int NOT NULL DEFAULT 0,
  client_ip varchar(64) NOT NULL DEFAULT '',
  request_id varchar(64) NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_recent_request_time ON recent_request(request_time);
