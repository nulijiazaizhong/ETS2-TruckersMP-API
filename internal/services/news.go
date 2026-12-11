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
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/clients/external"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/config"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/models"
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
}

func NewNewsService(client *external.Client, cacheStore newsCache, cfg config.NewsConfig) *NewsService {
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
	}
	if cfg.R2.MirrorTimeout.Duration > 0 {
		service.imageMirrorTimeout = cfg.R2.MirrorTimeout.Duration
	}
	if cfg.R2.Enabled() {
		imageStore := newR2NewsImageStore(client, cfg.R2)
		service.images = imageStore
		cacheDigest := sha256.Sum256([]byte(imageStore.publicBaseURL + "\x00" + imageStore.folder))
		service.cachePrefix = "news:r2:" + hex.EncodeToString(cacheDigest[:])[:12] + ":"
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
	type result struct {
		source config.NewsSourceConfig
		items  []models.NewsItem
		err    error
	}
	selected := make([]config.NewsSourceConfig, 0, len(s.sources))
	for _, source := range s.sources {
		if sourceKey == "" || source.Key == sourceKey {
			selected = append(selected, source)
		}
	}
	results := make(chan result, len(selected))
	var wait sync.WaitGroup
	for _, source := range selected {
		wait.Add(1)
		go func() {
			defer wait.Done()
			items, err := s.cachedSource(ctx, source)
			results <- result{source: source, items: items, err: err}
		}()
	}
	wait.Wait()
	close(results)

	items := make([]models.NewsItem, 0)
	for result := range results {
		if result.err != nil {
			if sourceKey != "" {
				return nil, NewError(http.StatusBadGateway, 500, "获取 "+result.source.Name+" 资讯失败", result.err)
			}
			slog.WarnContext(ctx, "fetch news source failed", "source", result.source.Key, "error", result.err)
			continue
		}
		items = append(items, result.items...)
	}
	for i := range items {
		items[i].ArticleURL, items[i].ShareURL = newsBlogURLs(s.blogBaseURL, items[i].Slug)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].PublishedAt.After(items[j].PublishedAt) })
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}

func (s *NewsService) cachedSource(ctx context.Context, source config.NewsSourceConfig) ([]models.NewsItem, error) {
	cacheKey := s.cachePrefix + source.Key
	var items []models.NewsItem
	hit, err := s.cache.GetJSON(ctx, cacheKey, &items)
	if err != nil {
		return nil, err
	}
	if hit {
		return items, nil
	}
	feedCtx, feedCancel := context.WithTimeout(ctx, s.feedTimeout)
	items, err = s.fetchSource(feedCtx, source)
	feedCancel()
	if err != nil {
		return nil, err
	}
	// 先以原始图片 URL 立即写入缓存并返回，保证接口不被图片镜像拖慢。
	if err := s.cache.SetJSON(ctx, cacheKey, items, s.ttl); err != nil {
		return nil, err
	}
	s.dispatchNewItems(ctx, source.Key, items)
	// 图片镜像异步在后台进行；完成后用镜像结果原子替换缓存，
	// 后续请求即可命中带 R2/CDN 图片的缓存。镜像失败不影响本次返回。
	s.mirrorInBackground(source.Key, cacheKey, items)
	return items, nil
}

// mirrorInBackground 在独立后台任务中镜像资讯图片。同一 source 同时只跑一个镜像任务，
// 避免重复下载。镜像完成后用镜像结果替换缓存；
// 若替换失败（如 Redis 异常）保留原始 URL 缓存，不影响可用性。
func (s *NewsService) mirrorInBackground(sourceKey, cacheKey string, seed []models.NewsItem) {
	if s.images == nil {
		return
	}
	s.mirrorMu.Lock()
	if s.mirrorInFlight[sourceKey] {
		s.mirrorMu.Unlock()
		return
	}
	s.mirrorInFlight[sourceKey] = true
	s.mirrorMu.Unlock()

	go func() {
		defer func() {
			s.mirrorMu.Lock()
			delete(s.mirrorInFlight, sourceKey)
			s.mirrorMu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), s.imageMirrorTimeout)
		defer cancel()
		items := cloneNewsItems(seed)
		s.mirrorImages(ctx, items)
		if err := s.cache.SetJSON(context.Background(), cacheKey, items, s.ttl); err != nil {
			slog.WarnContext(ctx, "update mirrored news cache failed, keeping original URLs",
				"source", sourceKey, "error", err)
		}
	}()
}

// cloneNewsItems 深拷贝一份资讯条目，避免后台镜像修改调用方仍持有的切片。
func cloneNewsItems(items []models.NewsItem) []models.NewsItem {
	if items == nil {
		return nil
	}
	clone := make([]models.NewsItem, len(items))
	for i, item := range items {
		clone[i] = item
		if item.Categories != nil {
			clone[i].Categories = append([]string(nil), item.Categories...)
		}
	}
	return clone
}

func (s *NewsService) dispatchNewItems(ctx context.Context, sourceKey string, items []models.NewsItem) {
	if s.blogBaseURL == "" || s.githubToken == "" {
		return
	}
	s.dispatchMu.Lock()
	defer s.dispatchMu.Unlock()

	stateKey := s.cachePrefix + "dispatched:" + sourceKey
	currentIDs := make([]string, 0, len(items))
	for _, item := range items {
		currentIDs = append(currentIDs, item.ID)
	}
	var knownIDs []string
	_, err := s.cache.GetJSON(ctx, stateKey, &knownIDs)
	if err != nil {
		slog.WarnContext(ctx, "load news dispatch state failed", "source", sourceKey, "error", err)
		return
	}
	known := make(map[string]bool, len(knownIDs))
	for _, id := range knownIDs {
		known[id] = true
	}
	newIDs := make([]string, 0)
	for _, id := range currentIDs {
		if !known[id] {
			newIDs = append(newIDs, id)
		}
	}
	if len(newIDs) == 0 {
		return
	}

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
	if err := s.cache.SetJSON(ctx, stateKey, currentIDs, 0); err != nil {
		slog.WarnContext(ctx, "save news dispatch state failed", "source", sourceKey, "error", err)
		return
	}
	slog.InfoContext(ctx, "news repository dispatch sent", "source", sourceKey, "repository", s.githubRepository, "new_items", len(newIDs))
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
	if image == "" {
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
