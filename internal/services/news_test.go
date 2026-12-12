package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/clients/external"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/config"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/models"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/repositories"
)

// memoryNewsStore 是 newsStore 的内存测试替身。
type memoryNewsStore struct {
	items map[string][]models.NewsItem // key: source
}

func newMemoryNewsStore() *memoryNewsStore {
	return &memoryNewsStore{items: make(map[string][]models.NewsItem)}
}

func (m *memoryNewsStore) SaveNewsArticle(_ context.Context, item models.NewsItem) error {
	list := m.items[item.Source]
	for i, existing := range list {
		if existing.ID == item.ID {
			list[i] = item
			return nil
		}
	}
	m.items[item.Source] = append(list, item)
	return nil
}

func (m *memoryNewsStore) NewsList(_ context.Context, source string, limit int) ([]models.NewsItem, error) {
	result := make([]models.NewsItem, 0)
	for _, list := range m.items {
		for _, item := range list {
			if source == "" || item.Source == source {
				result = append(result, item)
			}
		}
	}
	if limit > 0 && len(result) > limit {
		result = result[:limit]
	}
	return result, nil
}

func (m *memoryNewsStore) UpdateNewsArticleImages(_ context.Context, update repositories.NewsImageUpdate) error {
	for _, list := range m.items {
		for i := range list {
			if list[i].ID == update.ID {
				list[i].Image = update.Image
				list[i].Content = update.Content
				return nil
			}
		}
	}
	return nil
}

func (m *memoryNewsStore) NewsIDs(_ context.Context) (map[string]bool, error) {
	result := make(map[string]bool)
	for _, list := range m.items {
		for _, item := range list {
			result[item.ID] = true
		}
	}
	return result, nil
}

func TestParseRSSNews(t *testing.T) {
	data := []byte(`<rss version="2.0"><channel><item>
<title>Introducing Ray Anti-Cheat</title><link>https://truckersmp.com/blog/350</link>
<description><![CDATA[<p>Today, we are introducing Ray.</p><img src="https://static.truckersmp.com/cover.jpg">]]></description>
<enclosure url="https://static.truckersmp.com/cover.jpg"/><guid>350</guid>
<pubDate>Tue, 10 Nov 2026 10:29:52 +0000</pubDate><category>News</category>
</item></channel></rss>`)
	entries, err := parseFeed(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %d", len(entries))
	}
	item := buildNewsItem(config.NewsSourceConfig{Key: "truckersmp", Name: "TruckersMP"}, entries[0], "https://news.example.com")
	if item.Title != "Introducing Ray Anti-Cheat" || item.Image != "https://static.truckersmp.com/cover.jpg" {
		t.Fatalf("unexpected item: %+v", item)
	}
	if item.Description != "Today, we are introducing Ray." {
		t.Fatalf("description = %q", item.Description)
	}
	if !strings.HasPrefix(item.ArticleURL, "https://news.example.com/blog/introducing-ray-anti-cheat-") {
		t.Fatalf("article URL = %q", item.ArticleURL)
	}
	if item.PublishedAt.Format(time.RFC3339) != "2026-11-10T10:29:52Z" {
		t.Fatalf("publishedAt = %s", item.PublishedAt)
	}
}

func TestParseAtomNewsAndSanitizeHTML(t *testing.T) {
	data := []byte(`<feed xmlns="http://www.w3.org/2005/Atom"><entry>
<id>tag:blogger.com,1999:blog-1.post-2</id><published>2026-11-29T17:00:00+01:00</published>
<title>Think Before You MOD</title><link rel="alternate" href="https://blog.scssoft.com/2026/11/think-before-you-mod.html"/>
<author><name>Alex</name></author><content type="html"><![CDATA[
<div><a href="https://blogger.googleusercontent.com/full.jpg"><img src="https://blogger.googleusercontent.com/cover.jpg" onerror="alert(1)"></a>
<br>Dear community<script>alert(1)</script><a href="javascript:alert(1)">bad</a></div>]]></content>
</entry></feed>`)
	entries, err := parseFeed(data)
	if err != nil {
		t.Fatal(err)
	}
	item := buildNewsItem(config.NewsSourceConfig{Key: "scs", Name: "SCS Software"}, entries[0], "https://news.example.com")
	if item.Author != "Alex" || item.Image != "https://blogger.googleusercontent.com/cover.jpg" {
		t.Fatalf("unexpected item: %+v", item)
	}
	for _, forbidden := range []string{"script", "javascript:", "onerror", "alert(1)"} {
		if strings.Contains(item.Content, forbidden) {
			t.Fatalf("content contains %q: %s", forbidden, item.Content)
		}
	}
	if !strings.Contains(item.Content, `rel="noopener noreferrer nofollow"`) || !strings.Contains(item.Description, "Dear community") {
		t.Fatalf("unexpected sanitized content: %s / %s", item.Content, item.Description)
	}
}

type newsMemoryCache map[string][]byte

func (c newsMemoryCache) GetJSON(_ context.Context, key string, target any) (bool, error) {
	data, ok := c[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(data, target)
}

func (c newsMemoryCache) SetJSON(_ context.Context, key string, value any, _ time.Duration) error {
	data, err := json.Marshal(value)
	c[key] = data
	return err
}

func TestNewsServiceSyncWritesStoreAndListReadsIt(t *testing.T) {
	feedCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/feed" {
			http.NotFound(w, r)
			return
		}
		feedCalls++
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = w.Write([]byte(`<rss><channel><item><title>TruckersMP News</title><link>https://truckersmp.com/blog/350</link><guid>350</guid><pubDate>Tue, 10 Nov 2026 10:29:52 +0000</pubDate><description><![CDATA[<p>RSS summary</p><img src="https://static.truckersmp.com/cover.jpg">]]></description></item></channel></rss>`))
	}))
	defer server.Close()
	store := newMemoryNewsStore()
	service := NewNewsService(external.New(time.Second, 0, 0, 1000), newsMemoryCache{}, store, 0, config.NewsConfig{
		BlogBaseURL: "https://news.example.com",
		Sources:     []config.NewsSourceConfig{{Key: "truckersmp", Name: "TruckersMP", URL: server.URL + "/feed"}},
	})
	if err := service.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	items, err := service.List(context.Background(), "truckersmp", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Content != `<p>RSS summary</p><img src="https://static.truckersmp.com/cover.jpg">` || items[0].Description != "RSS summary" || items[0].Image != "https://static.truckersmp.com/cover.jpg" {
		t.Fatalf("unexpected items: %+v", items)
	}
	// List 不再访问源站：重复调用不应增加 feed 请求数。
	if _, err := service.List(context.Background(), "truckersmp", 10); err != nil {
		t.Fatal(err)
	}
	if feedCalls != 1 {
		t.Fatalf("feed calls = %d, want 1 (List must not hit upsource)", feedCalls)
	}
}

func TestNewsServiceSyncSkipsBlogDispatchWithoutBaseURL(t *testing.T) {
	dispatchCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed":
			_, _ = w.Write([]byte(`<rss><channel><item><title>SCS News</title><link>https://blog.scssoft.com/news</link><guid>news</guid><pubDate>Tue, 10 Nov 2026 10:29:52 +0000</pubDate></item></channel></rss>`))
		case "/repos/owner/blog/dispatches":
			dispatchCalls++
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	store := newMemoryNewsStore()
	service := NewNewsService(external.New(time.Second, 0, 0, 1000), newsMemoryCache{}, store, 0, config.NewsConfig{
		GitHubRepository: "owner/blog", GitHubToken: "test-token",
		Sources:          []config.NewsSourceConfig{{Key: "scs", Name: "SCS Software", URL: server.URL + "/feed"}},
	})
	service.githubAPIBaseURL = server.URL
	if err := service.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	items, err := service.List(context.Background(), "scs", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ArticleURL != "" || items[0].ShareURL != "" {
		t.Fatalf("blog integration is enabled without a base URL: %+v", items)
	}
	if dispatchCalls != 0 {
		t.Fatalf("dispatch calls = %d, want 0", dispatchCalls)
	}
}

func TestNewsServiceDispatchesOnlyNewItemsAndRetries(t *testing.T) {
	feedCalls := 0
	dispatchCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed":
			feedCalls++
			newEntry := ""
			if feedCalls > 1 {
				newEntry = `<item><title>New SCS News</title><link>https://blog.scssoft.com/new</link><guid>new</guid><pubDate>Tue, 01 Dec 2026 16:00:00 +0000</pubDate></item>`
			}
			_, _ = w.Write([]byte(`<rss><channel>` + newEntry + `<item><title>Old SCS News</title><link>https://blog.scssoft.com/old</link><guid>old</guid><pubDate>Tue, 10 Nov 2026 10:29:52 +0000</pubDate></item></channel></rss>`))
		case "/repos/owner/blog/dispatches":
			dispatchCalls++
			if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer test-token" {
				t.Errorf("unexpected dispatch method or authorization: %s", r.Method)
			}
			var body struct {
				EventType     string `json:"event_type"`
				ClientPayload struct {
					Source string   `json:"source"`
					IDs    []string `json:"ids"`
				} `json:"client_payload"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode dispatch: %v", err)
			}
			if body.EventType != "official-news-updated" || body.ClientPayload.Source != "scs" || len(body.ClientPayload.IDs) != 1 || !strings.HasPrefix(body.ClientPayload.IDs[0], "scs:") {
				t.Errorf("unexpected dispatch body: %+v", body)
			}
			if dispatchCalls == 2 {
				http.Error(w, `{"message":"temporary failure"}`, http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	store := newMemoryNewsStore()
	service := NewNewsService(external.New(time.Second, 0, 0, 1000), newsMemoryCache{}, store, 0, config.NewsConfig{
		BlogBaseURL: "https://news.example.com", CacheTTL: config.Duration{Duration: time.Hour},
		GitHubRepository: "owner/blog", GitHubToken: "test-token",
		Sources:          []config.NewsSourceConfig{{Key: "scs", Name: "SCS Software", URL: server.URL + "/feed"}},
	})
	service.githubAPIBaseURL = server.URL

	// 第一次同步：仅旧文章，dispatch 一次。
	if err := service.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if dispatchCalls != 1 {
		t.Fatalf("initial dispatch calls = %d, want 1", dispatchCalls)
	}
	// 第二次出现新文章：dispatch 携带新 ID。
	if err := service.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if dispatchCalls != 2 {
		t.Fatalf("second dispatch calls = %d, want 2", dispatchCalls)
	}
	// 第三次无新文章：不再 dispatch。
	if err := service.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if dispatchCalls != 2 {
		t.Fatalf("third dispatch calls = %d, want 2 (no new items)", dispatchCalls)
	}
}

func TestSanitizeHTMLConvertsYouTubeEmbedToSafeLink(t *testing.T) {
	content := sanitizeHTML(`<div><iframe src="https://www.youtube-nocookie.com/embed/aqz-KE-bpKQ"></iframe></div><p><iframe src="https://store.steampowered.com/widget/3793190/"></iframe></p><iframe src="https://example.com/embed"></iframe>`)
	if content != `<div><a href="https://www.youtube.com/watch?v=aqz-KE-bpKQ"></a></div><p><a href="https://store.steampowered.com/app/3793190/"></a></p>` {
		t.Fatalf("content = %q", content)
	}
}

func TestSanitizeHTMLKeepsSafeArticleMarkup(t *testing.T) {
	content := sanitizeHTML(`<h2>Title</h2><ul><li><strong>One</strong></li></ul><iframe src="https://example.com"></iframe><p>Text</p>`)
	if strings.Contains(content, "iframe") || !strings.Contains(content, "<h2>Title</h2>") || !strings.Contains(content, "<strong>One</strong>") {
		t.Fatalf("content = %q", content)
	}
}
