-- 资讯文章持久化：后台定时任务从 RSS 拉取、镜像图片到 R2 后写入，
-- /api/v1/news/list 仅读此表，不再访问上游源站。
CREATE TABLE IF NOT EXISTS news_article (
  id varchar(128) PRIMARY KEY,
  slug varchar(160) NOT NULL,
  source varchar(32) NOT NULL,
  source_name varchar(64) NOT NULL DEFAULT '',
  title varchar(512) NOT NULL DEFAULT '',
  description text NOT NULL DEFAULT '',
  content text NOT NULL DEFAULT '',
  image varchar(1024) NOT NULL DEFAULT '',
  link varchar(1024) NOT NULL DEFAULT '',
  article_url varchar(1024) NOT NULL DEFAULT '',
  share_url varchar(1024) NOT NULL DEFAULT '',
  published_at timestamptz NOT NULL,
  author varchar(128) NOT NULL DEFAULT '',
  categories jsonb NOT NULL DEFAULT '[]'::jsonb,
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_news_article_source_published ON news_article(source, published_at DESC);
CREATE INDEX IF NOT EXISTS idx_news_article_published ON news_article(published_at DESC);
