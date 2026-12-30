package services

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	stdhtml "html"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/clients/external"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/config"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/models"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/repositories"
	xhtml "golang.org/x/net/html"
)

type newsCache interface {
	GetJSON(context.Context, string, any) (bool, error)
	SetJSON(context.Context, string, any, time.Duration) error
}

type NewsService struct {
	client             *external.Client
	cache              newsCache
	ttl                time.Duration
	blogBaseURL        string
	sources            []config.NewsSourceConfig
	githubRepository   string
	githubToken        string
	githubAPIBaseURL   string
	images             newsImageStore
	cachePrefix        string
	feedTimeout        time.Duration
	imageMirrorTimeout time.Duration
	dispatchMu         sync.Mutex
	mirrorInFlight     map[string]bool
	mirrorMu           sync.Mutex
	repo               newsStore
	syncInterval       time.Duration
	imagePrefix        string
}

// newsStore 是资讯持久化所需的存储接口，由 repositories.Repository 实现。
type newsStore interface {
	NewsList(ctx context.Context, source string, limit int) ([]models.NewsItem, error)
	NewsIDs(ctx context.Context) (map[string]bool, error)
	PendingSCSCovers(ctx context.Context) ([]models.NewsItem, error)
	UpdateSCSCover(ctx context.Context, id, image string) error
	SaveNewsArticle(ctx context.Context, item models.NewsItem) error
	UpdateNewsArticleImages(ctx context.Context, update repositories.NewsImageUpdate) error
}

func NewNewsService(client *external.Client, cacheStore newsCache, store newsStore, syncInterval time.Duration, cfg config.NewsConfig) *NewsService {
	ttl := cfg.CacheTTL.Duration
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	blogBaseURL := strings.TrimRight(strings.TrimSpace(cfg.BlogBaseURL), "/")
	githubRepository := strings.TrimSpace(cfg.GitHubRepository)
	if githubRepository == "" {
		githubRepository = "nulijiazaizhong/Astro_Momo"
	}
	githubToken := strings.TrimSpace(cfg.GitHubToken)
	if blogBaseURL == "" {
		slog.Info("news blog integration disabled: NEWS_BLOG_BASE_URL is empty")
	} else if githubToken == "" {
		slog.Warn("news repository dispatch disabled: NEWS_GITHUB_TOKEN is empty")
	}
	service := &NewsService{
		client: client, cache: cacheStore, ttl: ttl, blogBaseURL: blogBaseURL, sources: cfg.Sources,
		githubRepository: githubRepository, githubToken: githubToken,
		githubAPIBaseURL: "https://api.github.com", cachePrefix: "news:",
		feedTimeout: 20 * time.Second, imageMirrorTimeout: 90 * time.Second,
		mirrorInFlight: make(map[string]bool),
		repo:           store, syncInterval: syncInterval,
	}
	if cfg.R2.MirrorTimeout.Duration > 0 {
		service.imageMirrorTimeout = cfg.R2.MirrorTimeout.Duration
	}
	if cfg.R2.Enabled() {
		imageStore := newR2NewsImageStore(client, cfg.R2)
		service.images = imageStore
		cacheDigest := sha256.Sum256([]byte(imageStore.publicBaseURL + "\x00" + imageStore.folder))
		service.cachePrefix = "news:r2:" + hex.EncodeToString(cacheDigest[:])[:12] + ":"
		service.imagePrefix = imageStore.publicBaseURL + "/" + imageStore.folder + "/"
		slog.Info("news R2 image mirroring enabled", "bucket", cfg.R2.Bucket, "public_base_url", cfg.R2.PublicBaseURL, "cdn_base_url", cfg.R2.CDNBaseURL, "folder", cfg.R2.ObjectFolder())
	}
	return service
}

func (s *NewsService) Sources() []string {
	result := make([]string, 0, len(s.sources))
	for _, source := range s.sources {
		result = append(result, source.Key)
	}
	return result
}

func (s *NewsService) List(ctx context.Context, sourceKey string, limit int) ([]models.NewsItem, error) {
	if s.repo == nil {
		return nil, NewError(http.StatusInternalServerError, 500, "资讯存储未初始化", nil)
	}
	items, err := s.repo.NewsList(ctx, sourceKey, limit)
	if err != nil {
		return nil, NewError(http.StatusInternalServerError, 500, "查询资讯失败", err)
	}
	for i := range items {
		if items[i].ArticleURL == "" && items[i].ShareURL == "" {
			items[i].ArticleURL, items[i].ShareURL = newsBlogURLs(s.blogBaseURL, items[i].Slug)
		}
	}
	return items, nil
}

// dispatchNewItems 对数据库中不存在的新文章发送 GitHub repository_dispatch，
// 通知 Astro_Momo 自动建文。新旧判断以 news_article 表为准。
func (s *NewsService) dispatchNewItems(ctx context.Context, sourceKey string, newIDs []string) {
	if s.blogBaseURL == "" || s.githubToken == "" || s.repo == nil {
		return
	}
	if len(newIDs) == 0 {
		return
	}
	s.dispatchMu.Lock()
	defer s.dispatchMu.Unlock()

	repository := strings.Split(s.githubRepository, "/")
	if len(repository) != 2 || repository[0] == "" || repository[1] == "" {
		slog.ErrorContext(ctx, "news GitHub repository is invalid", "repository", s.githubRepository)
		return
	}
	dispatchURL := fmt.Sprintf("%s/repos/%s/%s/dispatches", s.githubAPIBaseURL, url.PathEscape(repository[0]), url.PathEscape(repository[1]))
	headers := map[string]string{
		"Authorization":        "Bearer " + s.githubToken,
		"Accept":               "application/vnd.github+json",
		"X-GitHub-Api-Version": "2022-11-28",
	}
	body := map[string]any{
		"event_type":     "official-news-updated",
		"client_payload": map[string]any{"source": sourceKey, "ids": newIDs},
	}
	if err := s.client.DoJSON(ctx, http.MethodPost, dispatchURL, headers, body, nil); err != nil {
		slog.WarnContext(ctx, "news repository dispatch failed", "source", sourceKey, "repository", s.githubRepository, "new_items", len(newIDs), "error", err)
		return
	}
	slog.InfoContext(ctx, "news repository dispatch sent", "source", sourceKey, "repository", s.githubRepository, "new_items", len(newIDs))
}

// Sync 拉取所有配置的资讯源：镜像图片到 R2、写入数据库，并对新文章触发博客建文。
// 由后台定时任务调用，不在请求路径上执行。
func (s *NewsService) Sync(ctx context.Context) error {
	if s.repo == nil {
		return fmt.Errorf("news store is not configured")
	}
	var firstErr error
	for _, source := range s.sources {
		if err := s.syncSource(ctx, source); err != nil {
			slog.WarnContext(ctx, "news source sync failed", "source", source.Key, "error", err)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	s.backfillMirroredImages(ctx)
	return firstErr
}

func (s *NewsService) syncSource(ctx context.Context, source config.NewsSourceConfig) error {
	fetchCtx, cancel := context.WithTimeout(ctx, s.feedTimeout)
	items, err := s.fetchSource(fetchCtx, source)
	cancel()
	if err != nil {
		return err
	}
	known, err := s.repo.NewsIDs(ctx)
	if err != nil {
		return fmt.Errorf("load existing news ids: %w", err)
	}
	mirrorCtx, stop := context.WithTimeout(ctx, s.imageMirrorTimeout)
	defer stop()
	var fresh []models.NewsItem
	for i := range items {
		item := items[i]
		if known[item.ID] {
			continue
		}
		if (s.images != nil || item.Source == "scs") && mirrorCtx.Err() == nil {
			s.mirrorImages(mirrorCtx, items[i:i+1])
			item = items[i]
		}
		if item.ArticleURL == "" && item.ShareURL == "" {
			item.ArticleURL, item.ShareURL = newsBlogURLs(s.blogBaseURL, item.Slug)
		}
		if err := s.repo.SaveNewsArticle(ctx, item); err != nil {
			slog.WarnContext(ctx, "save news article failed", "source", source.Key, "id", item.ID, "error", err)
			continue
		}
		fresh = append(fresh, item)
	}
	if len(fresh) == 0 {
		slog.InfoContext(ctx, "news source up to date", "source", source.Key)
	} else {
		slog.InfoContext(ctx, "news articles synced", "source", source.Key, "new", len(fresh))
		freshIDs := make([]string, 0, len(fresh))
		for _, item := range fresh {
			freshIDs = append(freshIDs, item.ID)
		}
		s.dispatchNewItems(ctx, source.Key, freshIDs)
	}
	if source.Key == "scs" {
		return s.backfillSCSCovers(ctx, items)
	}
	return nil
}

func newsContentHasExternalImage(content, imagePrefix string) bool {
	if content == "" || imagePrefix == "" {
		return false
	}
	for {
		idx := strings.Index(content, "<img")
		if idx < 0 {
			return false
		}
		rest := content[idx:]
		end := strings.Index(rest, ">")
		if end < 0 {
			end = len(rest)
		}
		tag := rest[:end]
		if srcIdx := strings.Index(tag, "src="); srcIdx >= 0 {
			quoted := tag[srcIdx+4:]
			if len(quoted) > 0 && (quoted[0] == 0x22 || quoted[0] == 0x27) {
				quoted = quoted[1:]
				if qEnd := strings.IndexAny(quoted, "'\""); qEnd >= 0 {
					quoted = quoted[:qEnd]
				}
			}
			if quoted != "" && !strings.HasPrefix(quoted, imagePrefix) {
				return true
			}
		}
		content = rest[end:]
	}
}

func (s *NewsService) backfillMirroredImages(ctx context.Context) {
	if s.repo == nil {
		return
	}
	source := ""
	if s.images == nil {
		source = "scs"
	}
	items, err := s.repo.NewsList(ctx, source, 0)
	if err != nil {
		slog.WarnContext(ctx, "backfill: load news articles failed", "error", err)
		return
	}
	// 旧封面的选图依赖正文里的 Blogger 原图链接，选定之前不能覆盖这些地址。
	pending, err := s.repo.PendingSCSCovers(ctx)
	if err != nil {
		slog.WarnContext(ctx, "backfill: load pending SCS covers failed", "error", err)
		return
	}
	waitForCover := make(map[string]bool, len(pending))
	for _, item := range pending {
		waitForCover[item.ID] = true
	}
	mirrorCtx, cancel := context.WithTimeout(ctx, s.imageMirrorTimeout)
	defer cancel()
	updated := 0
	for i := range items {
		if mirrorCtx.Err() != nil {
			break
		}
		item := items[i]
		if waitForCover[item.ID] {
			continue
		}
		scsImages := item.Source == "scs" && (strings.Contains(item.Content, "blogger.googleusercontent.com/") || strings.Contains(item.Content, ".bp.blogspot.com/"))
		externalCover := item.Image != "" && !s.isMirrored(item.Image)
		if !scsImages && (s.images == nil || !externalCover && !newsContentHasExternalImage(item.Content, s.imagePrefix)) {
			continue
		}
		s.mirrorImages(mirrorCtx, items[i:i+1])
		if items[i].Image == item.Image && items[i].Content == item.Content {
			continue
		}
		if err := s.repo.UpdateNewsArticleImages(ctx, repositories.NewsImageUpdate{
			ID: item.ID, Image: items[i].Image, Content: items[i].Content,
		}); err != nil {
			slog.WarnContext(ctx, "backfill: update article images failed", "id", item.ID, "error", err)
			continue
		}
		updated++
	}
	if updated > 0 {
		slog.InfoContext(ctx, "news article images backfilled", "articles", updated)
	}
}

// StartSyncLoop 启动后台定时同步。首次延迟 initialDelay 后执行，之后每 interval 一次。
func (s *NewsService) StartSyncLoop(ctx context.Context, interval, initialDelay time.Duration) {
	if interval <= 0 {
		return
	}
	go func() {
		if initialDelay > 0 {
			timer := time.NewTimer(initialDelay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
		if err := s.Sync(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "initial news sync failed", "error", err)
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := s.Sync(ctx); err != nil && ctx.Err() == nil {
					slog.WarnContext(ctx, "news sync failed", "error", err)
				}
			}
		}
	}()
}

type feedEntry struct {
	ID          string
	Title       string
	Link        string
	Description string
	Content     string
	Image       string
	PublishedAt time.Time
	Author      string
	Categories  []string
}

func (s *NewsService) fetchSource(ctx context.Context, source config.NewsSourceConfig) ([]models.NewsItem, error) {
	data, err := s.client.GetBytes(ctx, source.URL, nil)
	if err != nil {
		return nil, err
	}
	entries, err := parseFeed(data)
	if err != nil {
		return nil, fmt.Errorf("parse %s feed: %w", source.Key, err)
	}
	items := make([]models.NewsItem, 0, len(entries))
	for _, entry := range entries {
		if entry.Title == "" || entry.Link == "" || entry.PublishedAt.IsZero() {
			continue
		}
		items = append(items, buildNewsItem(source, entry, s.blogBaseURL))
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("%s feed contains no usable entries", source.Key)
	}
	return items, nil
}

type rssDocument struct {
	Items []struct {
		Title       string `xml:"title"`
		Link        string `xml:"link"`
		GUID        string `xml:"guid"`
		Description string `xml:"description"`
		Content     string `xml:"http://purl.org/rss/1.0/modules/content/ encoded"`
		PubDate     string `xml:"pubDate"`
		Creator     string `xml:"http://purl.org/dc/elements/1.1/ creator"`
		Enclosure   struct {
			URL string `xml:"url,attr"`
		} `xml:"enclosure"`
		Categories []string `xml:"category"`
	} `xml:"channel>item"`
}

type atomDocument struct {
	Entries []struct {
		ID        string `xml:"id"`
		Title     string `xml:"title"`
		Content   string `xml:"content"`
		Summary   string `xml:"summary"`
		Published string `xml:"published"`
		Updated   string `xml:"updated"`
		Links     []struct {
			Href string `xml:"href,attr"`
			Rel  string `xml:"rel,attr"`
		} `xml:"link"`
		Author struct {
			Name string `xml:"name"`
		} `xml:"author"`
		Categories []struct {
			Term string `xml:"term,attr"`
		} `xml:"category"`
	} `xml:"entry"`
}

func parseJSONFeed(data []byte) (entries []feedEntry, ok bool, err error) {
	trimmed := bytes.TrimLeft(data, " \t\r\n")
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, false, nil
	}
	var document struct {
		Feed struct {
			Entry []struct {
				ID struct {
					Text string `json:"$t"`
				} `json:"id"`
				Published struct {
					Text string `json:"$t"`
				} `json:"published"`
				Updated struct {
					Text string `json:"$t"`
				} `json:"updated"`
				Title struct {
					Text string `json:"$t"`
				} `json:"title"`
				Content struct {
					Type string `json:"type"`
					Text string `json:"$t"`
				} `json:"content"`
				Summary *struct {
					Text string `json:"$t"`
				} `json:"summary"`
				Links []struct {
					Rel  string `json:"rel"`
					Href string `json:"href"`
				} `json:"link"`
				Author []struct {
					Name struct {
						Text string `json:"$t"`
					} `json:"name"`
				} `json:"author"`
				Categories []struct {
					Term string `json:"term"`
				} `json:"category"`
				MediaThumbnail *struct {
					URL string `json:"url"`
				} `json:"media$thumbnail"`
			} `json:"entry"`
		} `json:"feed"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		return nil, true, fmt.Errorf("parse JSON feed: %w", err)
	}
	for _, entry := range document.Feed.Entry {
		link := ""
		for _, candidate := range entry.Links {
			if candidate.Rel == "" || candidate.Rel == "alternate" {
				link = strings.TrimSpace(candidate.Href)
				break
			}
		}
		published := entry.Published.Text
		if published == "" {
			published = entry.Updated.Text
		}
		summary := ""
		if entry.Summary != nil {
			summary = entry.Summary.Text
		}
		content := entry.Content.Text
		if content == "" {
			content = summary
		}
		image := ""
		if entry.MediaThumbnail != nil {
			image = strings.TrimSpace(entry.MediaThumbnail.URL)
		}
		author := ""
		if len(entry.Author) > 0 {
			author = entry.Author[0].Name.Text
		}
		categories := make([]string, 0, len(entry.Categories))
		for _, category := range entry.Categories {
			categories = append(categories, category.Term)
		}
		entries = append(entries, feedEntry{
			ID: strings.TrimSpace(entry.ID.Text), Title: plainInline(entry.Title.Text), Link: link,
			Description: summary, Content: content, Image: image,
			PublishedAt: parseFeedTime(published), Author: plainInline(author), Categories: cleanStrings(categories),
		})
	}
	return entries, true, nil
}

func parseFeed(data []byte) ([]feedEntry, error) {
	if entries, ok, err := parseJSONFeed(data); ok || err != nil {
		return entries, err
	}
	var rss rssDocument
	if err := xml.Unmarshal(data, &rss); err == nil && len(rss.Items) > 0 {
		entries := make([]feedEntry, 0, len(rss.Items))
		for _, item := range rss.Items {
			content := item.Content
			if content == "" {
				content = item.Description
			}
			id := strings.TrimSpace(item.GUID)
			if id == "" {
				id = strings.TrimSpace(item.Link)
			}
			entries = append(entries, feedEntry{
				ID: id, Title: plainInline(item.Title), Link: strings.TrimSpace(item.Link),
				Description: item.Description, Content: content, Image: strings.TrimSpace(item.Enclosure.URL),
				PublishedAt: parseFeedTime(item.PubDate), Author: plainInline(item.Creator), Categories: cleanStrings(item.Categories),
			})
		}
		return entries, nil
	}

	var atom atomDocument
	if err := xml.Unmarshal(data, &atom); err != nil {
		return nil, err
	}
	entries := make([]feedEntry, 0, len(atom.Entries))
	for _, item := range atom.Entries {
		link := ""
		for _, candidate := range item.Links {
			if candidate.Rel == "" || candidate.Rel == "alternate" {
				link = strings.TrimSpace(candidate.Href)
				break
			}
		}
		published := item.Published
		if published == "" {
			published = item.Updated
		}
		categories := make([]string, 0, len(item.Categories))
		for _, category := range item.Categories {
			categories = append(categories, category.Term)
		}
		content := item.Content
		if content == "" {
			content = item.Summary
		}
		entries = append(entries, feedEntry{
			ID: strings.TrimSpace(item.ID), Title: plainInline(item.Title), Link: link,
			Description: item.Summary, Content: content, PublishedAt: parseFeedTime(published),
			Author: plainInline(item.Author.Name), Categories: cleanStrings(categories),
		})
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("no RSS or Atom entries found")
	}
	return entries, nil
}

func parseFeedTime(value string) time.Time {
	value = strings.TrimSpace(value)
	for _, layout := range []string{time.RFC3339, time.RFC1123Z, time.RFC1123, time.RFC822Z, time.RFC822} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed
		}
	}
	return time.Time{}
}

func buildNewsItem(source config.NewsSourceConfig, entry feedEntry, blogBaseURL string) models.NewsItem {
	id := entry.ID
	if id == "" {
		id = entry.Link
	}
	digest := sha256.Sum256([]byte(source.Key + ":" + id))
	shortHash := hex.EncodeToString(digest[:])[:12]
	slug := slugify(entry.Title) + "-" + shortHash
	content := sanitizeHTML(entry.Content)
	summarySource := entry.Description
	if strings.TrimSpace(summarySource) == "" {
		summarySource = content
	}
	description := truncateRunes(plainText(summarySource), 260)
	image := safeHTTPURL(entry.Image)
	if source.Key == "scs" {
		if cover := scsCover(entry.Content); cover != "" {
			image = cover
		}
	} else if image == "" {
		image = firstImage(content)
	}
	categories := cleanStrings(entry.Categories)
	if categories == nil {
		categories = []string{}
	}
	articleURL, shareURL := newsBlogURLs(blogBaseURL, slug)
	return models.NewsItem{
		ID: source.Key + ":" + shortHash, Slug: slug, Source: source.Key, SourceName: source.Name,
		Title: entry.Title, Description: description, Content: content, Image: image, Link: entry.Link,
		ArticleURL: articleURL, ShareURL: shareURL,
		PublishedAt: entry.PublishedAt, Author: entry.Author, Categories: categories,
	}
}

func newsBlogURLs(blogBaseURL, slug string) (string, string) {
	if blogBaseURL == "" {
		return "", ""
	}
	return blogBaseURL + "/blog/" + slug + "/", blogBaseURL + "/share/" + slug + ".png"
}

func slugify(value string) string {
	var result strings.Builder
	separator := false
	for _, char := range strings.ToLower(value) {
		if char > unicode.MaxASCII || (!unicode.IsLetter(char) && !unicode.IsNumber(char)) {
			if result.Len() > 0 {
				separator = true
			}
			continue
		}
		if separator && result.Len() > 0 {
			result.WriteByte('-')
		}
		separator = false
		result.WriteRune(char)
		if result.Len() >= 72 {
			break
		}
	}
	slug := strings.Trim(result.String(), "-")
	if slug == "" {
		return "news"
	}
	return slug
}

func plainInline(value string) string {
	return strings.Join(strings.Fields(stdhtml.UnescapeString(value)), " ")
}

func cleanStrings(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if cleaned := plainInline(value); cleaned != "" {
			result = append(result, cleaned)
		}
	}
	return result
}

func truncateRunes(value string, limit int) string {
	chars := []rune(value)
	if len(chars) <= limit {
		return value
	}
	truncated := string(chars[:limit-1])
	if lastSpace := strings.LastIndex(truncated, " "); lastSpace > limit/2 {
		truncated = truncated[:lastSpace]
	}
	return strings.TrimSpace(truncated) + "…"
}

var skippedHTMLTags = map[string]bool{
	"script": true, "style": true, "iframe": true, "object": true, "embed": true,
	"form": true, "input": true, "button": true, "svg": true, "math": true, "noscript": true, "template": true,
}

var allowedHTMLTags = map[string]bool{
	"p": true, "div": true, "br": true, "hr": true, "img": true, "a": true,
	"b": true, "strong": true, "i": true, "em": true, "u": true, "s": true,
	"ul": true, "ol": true, "li": true, "blockquote": true, "pre": true, "code": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "figure": true, "figcaption": true,
	"table": true, "thead": true, "tbody": true, "tr": true, "th": true, "td": true,
}

func sanitizeHTML(value string) string {
	document, err := xhtml.Parse(strings.NewReader(value))
	if err != nil {
		return ""
	}
	var output strings.Builder
	for node := document.FirstChild; node != nil; node = node.NextSibling {
		writeSanitizedHTML(&output, node)
	}
	return output.String()
}

func writeSanitizedHTML(output *strings.Builder, node *xhtml.Node) {
	if node.Type == xhtml.TextNode {
		output.WriteString(stdhtml.EscapeString(node.Data))
		return
	}
	if node.Type != xhtml.ElementNode {
		return
	}
	tag := strings.ToLower(node.Data)
	if tag == "iframe" {
		for _, attribute := range node.Attr {
			if strings.EqualFold(attribute.Key, "src") {
				if id := newsYouTubeVideoID(attribute.Val); id != "" {
					output.WriteString(`<a href="https://www.youtube.com/watch?v=` + id + `"></a>`)
				}
				if appID := newsSteamAppID(attribute.Val); appID != "" {
					output.WriteString(`<a href="https://store.steampowered.com/app/` + appID + `/"></a>`)
				}
			}
		}
		return
	}
	if skippedHTMLTags[tag] {
		return
	}
	allowed := allowedHTMLTags[tag]
	if allowed {
		output.WriteByte('<')
		output.WriteString(tag)
		for _, attribute := range node.Attr {
			key := strings.ToLower(attribute.Key)
			if !allowedHTMLAttribute(tag, key) {
				continue
			}
			value := attribute.Val
			if key == "href" || key == "src" {
				value = safeHTTPURL(value)
				if value == "" {
					continue
				}
			}
			output.WriteByte(' ')
			output.WriteString(key)
			output.WriteString(`="`)
			output.WriteString(stdhtml.EscapeString(value))
			output.WriteByte('"')
		}
		if tag == "a" {
			output.WriteString(` target="_blank" rel="noopener noreferrer nofollow"`)
		}
		output.WriteByte('>')
	}
	if tag != "img" && tag != "br" && tag != "hr" {
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			writeSanitizedHTML(output, child)
		}
		if allowed {
			output.WriteString("</" + tag + ">")
		}
	}
}

func allowedHTMLAttribute(tag, key string) bool {
	if key == "alt" || key == "title" {
		return tag == "img" || tag == "a"
	}
	if key == "width" || key == "height" {
		return tag == "img"
	}
	return (tag == "a" && key == "href") || (tag == "img" && key == "src")
}

func safeHTTPURL(value string) string {
	value = strings.TrimSpace(value)
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil {
		return ""
	}
	return parsed.String()
}

func newsYouTubeVideoID(value string) string {
	parsed, err := url.Parse(safeHTTPURL(value))
	if err != nil {
		return ""
	}
	host := strings.TrimPrefix(strings.ToLower(parsed.Hostname()), "www.")
	id := ""
	switch host {
	case "youtu.be":
		id = strings.Split(strings.Trim(parsed.Path, "/"), "/")[0]
	case "youtube.com", "m.youtube.com", "youtube-nocookie.com":
		if parsed.Path == "/watch" {
			id = parsed.Query().Get("v")
		} else {
			parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
			if len(parts) >= 2 && (parts[0] == "embed" || parts[0] == "shorts" || parts[0] == "live") {
				id = parts[1]
			}
		}
	}
	if len(id) != 11 {
		return ""
	}
	for _, char := range id {
		if (char < 'a' || char > 'z') && (char < 'A' || char > 'Z') && (char < '0' || char > '9') && char != '_' && char != '-' {
			return ""
		}
	}
	return id
}

func newsSteamAppID(value string) string {
	parsed, err := url.Parse(safeHTTPURL(value))
	if err != nil || !strings.EqualFold(parsed.Hostname(), "store.steampowered.com") {
		return ""
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(parts) != 2 || parts[0] != "widget" {
		return ""
	}
	for _, char := range parts[1] {
		if char < '0' || char > '9' {
			return ""
		}
	}
	return parts[1]
}

func firstImage(content string) string {
	document, err := xhtml.Parse(strings.NewReader(content))
	if err != nil {
		return ""
	}
	var find func(*xhtml.Node) string
	find = func(node *xhtml.Node) string {
		if node.Type == xhtml.ElementNode && node.Data == "img" {
			for _, attribute := range node.Attr {
				if attribute.Key == "src" {
					return safeHTTPURL(attribute.Val)
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if found := find(child); found != "" {
				return found
			}
		}
		return ""
	}
	return find(document)
}

func plainText(value string) string {
	document, err := xhtml.Parse(strings.NewReader(value))
	if err != nil {
		return plainInline(value)
	}
	var output strings.Builder
	var walk func(*xhtml.Node)
	walk = func(node *xhtml.Node) {
		if node.Type == xhtml.TextNode {
			output.WriteString(node.Data)
			output.WriteByte(' ')
		}
		if node.Type == xhtml.ElementNode && skippedHTMLTags[node.Data] {
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(document)
	return strings.Join(strings.Fields(output.String()), " ")
}
