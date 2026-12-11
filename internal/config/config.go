package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Duration struct{ time.Duration }

type SteamVersionGameConfig struct {
	Key           string   `yaml:"key"`
	AppID         int      `yaml:"app_id"`
	DepotID       int      `yaml:"depot_id"`
	Executable    string   `yaml:"executable"`
	FileRules     []string `yaml:"file_rules"`
	VersionSuffix string   `yaml:"version_suffix"`
}

type DepotDownloaderConfig struct {
	Enabled  bool                     `yaml:"enabled"`
	Timeout  Duration                 `yaml:"timeout"`
	WorkDir  string                   `yaml:"work_dir"`
	Path     string                   `yaml:"path"`
	Execute  string                   `yaml:"execute"`
	ExifTool string                   `yaml:"exiftool"`
	Username string                   `yaml:"-"`
	Password string                   `yaml:"-"`
	Games    []SteamVersionGameConfig `yaml:"games"`
}

type NewsSourceConfig struct {
	Key  string `yaml:"key"`
	Name string `yaml:"name"`
	URL  string `yaml:"url"`
}

type NewsR2Config struct {
	AccountID       string   `yaml:"account_id"`
	AccessKeyID     string   `yaml:"access_key_id"`
	SecretAccessKey string   `yaml:"secret_access_key"`
	Bucket          string   `yaml:"bucket"`
	PublicBaseURL   string   `yaml:"public_base_url"`
	CDNBaseURL      string   `yaml:"cdn_base_url"`
	Folder          string   `yaml:"folder"`
	MirrorTimeout   Duration `yaml:"mirror_timeout"`
}

func (c NewsR2Config) Enabled() bool {
	return c.AccountID != "" && c.AccessKeyID != "" && c.SecretAccessKey != "" && c.Bucket != "" && c.PublicBaseURL != ""
}

func (c NewsR2Config) ObjectFolder() string {
	folder := strings.Trim(strings.TrimSpace(c.Folder), "/")
	if folder == "" {
		return "news"
	}
	return path.Clean(folder)
}

type NewsConfig struct {
	BlogBaseURL      string             `yaml:"blog_base_url"`
	CacheTTL         Duration           `yaml:"cache_ttl"`
	SyncInterval     Duration           `yaml:"sync_interval"`
	GitHubRepository string             `yaml:"github_repository"`
	GitHubToken      string             `yaml:"github_token"`
	R2               NewsR2Config       `yaml:"r2"`
	Sources          []NewsSourceConfig `yaml:"sources"`
}

func (d *Duration) UnmarshalYAML(value *yaml.Node) error {
	parsed, err := time.ParseDuration(value.Value)
	if err != nil {
		return err
	}
	d.Duration = parsed
	return nil
}

type Config struct {
	Server struct {
		Host            string   `yaml:"host"`
		Port            int      `yaml:"port"`
		Mode            string   `yaml:"mode"`
		ShutdownTimeout Duration `yaml:"shutdown_timeout"`
	} `yaml:"server"`
	Log struct {
		Level string `yaml:"level"`
	} `yaml:"log"`
	Database struct {
		Host     string `yaml:"host"`
		Port     int    `yaml:"port"`
		User     string `yaml:"user"`
		Password string `yaml:"password"`
		Name     string `yaml:"name"`
		SSLMode  string `yaml:"sslmode"`
		MaxConns int32  `yaml:"max_conns"`
	} `yaml:"database"`
	Redis struct {
		Addr     string `yaml:"addr"`
		Password string `yaml:"password"`
		DB       int    `yaml:"db"`
	} `yaml:"redis"`
	HTTP struct {
		Timeout           Duration `yaml:"timeout"`
		Retries           int      `yaml:"retries"`
		RetryBackoff      Duration `yaml:"retry_backoff"`
		RequestsPerMinute int      `yaml:"requests_per_minute"`
	} `yaml:"http"`
	Cache struct {
		PlayerTTL      Duration `yaml:"player_ttl"`
		VTCTTL         Duration `yaml:"vtc_ttl"`
		MemberTTL      Duration `yaml:"member_ttl"`
		EventTTL       Duration `yaml:"event_ttl"`
		TranslationTTL Duration `yaml:"translation_ttl"`
	} `yaml:"cache"`
	RateLimit struct {
		Enabled           bool `yaml:"enabled"`
		RequestsPerMinute int  `yaml:"requests_per_minute"`
		Burst             int  `yaml:"burst"`
	} `yaml:"rate_limit"`
	Security struct {
		APIKey string `yaml:"api_key"`
	} `yaml:"security"`
	Sync struct {
		Enabled         bool     `yaml:"enabled"`
		ServerInterval  Duration `yaml:"server_interval"`
		MapInterval     Duration `yaml:"map_interval"`
		VersionInterval Duration `yaml:"version_interval"`
		DLCInterval     Duration `yaml:"dlc_interval"`
	} `yaml:"sync"`
	DepotDownloader DepotDownloaderConfig `yaml:"depot_downloader"`
	TruckersMP      struct {
		BaseURL string `yaml:"base_url"`
		MapURL  string `yaml:"map_url"`
	} `yaml:"truckersmp"`
	Trucky struct {
		BaseURL string `yaml:"base_url"`
	} `yaml:"trucky"`
	Steam struct {
		BaseURL string `yaml:"base_url"`
	} `yaml:"steam"`
	AI struct {
		BaseURL string `yaml:"base_url"`
		APIKey  string `yaml:"api_key"`
		Model   string `yaml:"model"`
		Prompt  string `yaml:"prompt"`
	} `yaml:"ai"`
	Baidu struct {
		AppID string `yaml:"app_id"`
		Key   string `yaml:"key"`
	} `yaml:"baidu"`
	News NewsConfig `yaml:"news"`
}

func Load(path string) (*Config, error) {
	cfg := &Config{}
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("read config: %w", err)
	}
	if len(data) > 0 {
		if err := yaml.Unmarshal(data, cfg); err != nil {
			return nil, fmt.Errorf("parse config: %w", err)
		}
	}

	overrides := []struct {
		key   string
		apply func(string) error
	}{
		{"PORT", func(v string) error { return setInt(v, &cfg.Server.Port) }},
		{"SERVER_HOST", func(v string) error { cfg.Server.Host = v; return nil }},
		{"GIN_MODE", func(v string) error { cfg.Server.Mode = v; return nil }},
		{"LOG_LEVEL", func(v string) error { cfg.Log.Level = v; return nil }},
		{"DB_HOST", func(v string) error { cfg.Database.Host = v; return nil }},
		{"DB_PORT", func(v string) error { return setInt(v, &cfg.Database.Port) }},
		{"DB_USER", func(v string) error { cfg.Database.User = v; return nil }},
		{"DB_PASSWORD", func(v string) error { cfg.Database.Password = v; return nil }},
		{"DB_NAME", func(v string) error { cfg.Database.Name = v; return nil }},
		{"DB_SSLMODE", func(v string) error { cfg.Database.SSLMode = v; return nil }},
		{"REDIS_ADDR", func(v string) error { cfg.Redis.Addr = v; return nil }},
		{"REDIS_PASSWORD", func(v string) error { cfg.Redis.Password = v; return nil }},
		{"REDIS_DB", func(v string) error { return setInt(v, &cfg.Redis.DB) }},
		{"API_KEY", func(v string) error { cfg.Security.APIKey = v; return nil }},
		{"AI_BASE_URL", func(v string) error { cfg.AI.BaseURL = v; return nil }},
		{"AI_API_KEY", func(v string) error { cfg.AI.APIKey = v; return nil }},
		{"AI_MODEL", func(v string) error { cfg.AI.Model = v; return nil }},
		{"BAIDU_TRANSLATE_APP_ID", func(v string) error { cfg.Baidu.AppID = v; return nil }},
		{"BAIDU_TRANSLATE_KEY", func(v string) error { cfg.Baidu.Key = v; return nil }},
		{"SYNC_ENABLED", func(v string) error { return setBool(v, &cfg.Sync.Enabled) }},
		{"DEPOT_DOWNLOADER_ENABLED", func(v string) error { return setBool(v, &cfg.DepotDownloader.Enabled) }},
		{"DEPOT_DOWNLOADER_PATH", func(v string) error { cfg.DepotDownloader.Path = v; return nil }},
		{"DEPOT_DOWNLOADER_EXECUTE", func(v string) error { cfg.DepotDownloader.Execute = v; return nil }},
		{"DEPOT_DOWNLOADER_EXIFTOOL", func(v string) error { cfg.DepotDownloader.ExifTool = v; return nil }},
		{"DEPOT_DOWNLOADER_STEAM_USERNAME", func(v string) error { cfg.DepotDownloader.Username = v; return nil }},
		{"DEPOT_DOWNLOADER_STEAM_PASSWORD", func(v string) error { cfg.DepotDownloader.Password = v; return nil }},
		{"STEAM_VERSION_WORK_DIR", func(v string) error { cfg.DepotDownloader.WorkDir = v; return nil }},
		{"RATE_LIMIT_ENABLED", func(v string) error { return setBool(v, &cfg.RateLimit.Enabled) }},
		{"RATE_LIMIT_RPM", func(v string) error { return setInt(v, &cfg.RateLimit.RequestsPerMinute) }},
		{"HTTP_RPM", func(v string) error { return setInt(v, &cfg.HTTP.RequestsPerMinute) }},
		{"NEWS_BLOG_BASE_URL", func(v string) error { cfg.News.BlogBaseURL = v; return nil }},
		{"NEWS_GITHUB_REPOSITORY", func(v string) error { cfg.News.GitHubRepository = v; return nil }},
		{"NEWS_GITHUB_TOKEN", func(v string) error { cfg.News.GitHubToken = v; return nil }},
		{"NEWS_R2_ACCOUNT_ID", func(v string) error { cfg.News.R2.AccountID = v; return nil }},
		{"NEWS_R2_ACCESS_KEY_ID", func(v string) error { cfg.News.R2.AccessKeyID = v; return nil }},
		{"NEWS_R2_SECRET_ACCESS_KEY", func(v string) error { cfg.News.R2.SecretAccessKey = v; return nil }},
		{"NEWS_R2_BUCKET", func(v string) error { cfg.News.R2.Bucket = v; return nil }},
		{"NEWS_R2_PUBLIC_BASE_URL", func(v string) error { cfg.News.R2.PublicBaseURL = v; return nil }},
		{"NEWS_R2_CDN_BASE_URL", func(v string) error { cfg.News.R2.CDNBaseURL = v; return nil }},
		{"NEWS_R2_FOLDER", func(v string) error { cfg.News.R2.Folder = v; return nil }},
		{"NEWS_R2_MIRROR_TIMEOUT", func(v string) error {
			parsed, err := time.ParseDuration(v)
			cfg.News.R2.MirrorTimeout.Duration = parsed
			return err
		}},
	}
	for _, override := range overrides {
		if value, ok := os.LookupEnv(override.key); ok {
			if err := override.apply(value); err != nil {
				return nil, fmt.Errorf("invalid %s: %w", override.key, err)
			}
		}
	}

	if cfg.News.R2.MirrorTimeout.Duration <= 0 {
		cfg.News.R2.MirrorTimeout.Duration = 5 * time.Minute
	}
	r2Configured := cfg.News.R2.AccountID != "" || cfg.News.R2.AccessKeyID != "" || cfg.News.R2.SecretAccessKey != "" || cfg.News.R2.Bucket != "" || cfg.News.R2.PublicBaseURL != "" || cfg.News.R2.CDNBaseURL != ""
	if r2Configured && !cfg.News.R2.Enabled() {
		return nil, fmt.Errorf("incomplete news R2 configuration")
	}
	if cfg.News.R2.Enabled() {
		for _, rawURL := range []string{cfg.News.R2.PublicBaseURL, cfg.News.R2.CDNBaseURL} {
			if rawURL == "" {
				continue
			}
			publicURL, err := url.Parse(rawURL)
			if err != nil || (publicURL.Scheme != "https" && publicURL.Scheme != "http") || publicURL.Host == "" || publicURL.User != nil || publicURL.RawQuery != "" || publicURL.Fragment != "" {
				return nil, fmt.Errorf("invalid NEWS_R2_PUBLIC_BASE_URL or NEWS_R2_CDN_BASE_URL")
			}
		}
		folder := cfg.News.R2.ObjectFolder()
		if folder == "." || folder == ".." || strings.HasPrefix(folder, "../") || strings.Contains(folder, `\`) {
			return nil, fmt.Errorf("invalid NEWS_R2_FOLDER")
		}
	}
	if cfg.Server.Port < 1 || cfg.Server.Port > 65535 || cfg.Database.Host == "" || cfg.Database.Name == "" || cfg.Redis.Addr == "" {
		return nil, fmt.Errorf("invalid server, database, or redis configuration")
	}
	if cfg.HTTP.RequestsPerMinute < 1 || cfg.HTTP.Timeout.Duration <= 0 || cfg.Server.ShutdownTimeout.Duration <= 0 {
		return nil, fmt.Errorf("invalid HTTP or timeout configuration")
	}
	return cfg, nil
}

func (c *Config) DatabaseURL() string {
	u := &url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(c.Database.User, c.Database.Password),
		Host:   net.JoinHostPort(c.Database.Host, strconv.Itoa(c.Database.Port)),
		Path:   c.Database.Name,
	}
	query := url.Values{"sslmode": {c.Database.SSLMode}}
	u.RawQuery = query.Encode()
	return u.String()
}

func setInt(value string, target *int) error {
	parsed, err := strconv.Atoi(value)
	if err == nil {
		*target = parsed
	}
	return err
}

func setBool(value string, target *bool) error {
	parsed, err := strconv.ParseBool(value)
	if err == nil {
		*target = parsed
	}
	return err
}
