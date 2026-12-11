package services

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/clients/external"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/config"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/models"
)

type newsImageStoreFunc func(context.Context, string) (string, error)

func (f newsImageStoreFunc) Mirror(ctx context.Context, sourceURL string) (string, error) {
	return f(ctx, sourceURL)
}

type recordingNewsImageUploader struct {
	mu           sync.Mutex
	paths        []string
	contentTypes []string
	fail         bool
}

func (u *recordingNewsImageUploader) PutObject(_ context.Context, input *s3.PutObjectInput, _ ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	file, ok := input.Body.(*os.File)
	if !ok {
		return nil, errors.New("upload body is not a temporary file")
	}
	if _, err := io.ReadAll(file); err != nil {
		return nil, err
	}
	u.mu.Lock()
	u.paths = append(u.paths, file.Name())
	if input.ContentType != nil {
		u.contentTypes = append(u.contentTypes, *input.ContentType)
	}
	fail := u.fail
	u.mu.Unlock()
	if fail {
		return nil, errors.New("upload failed")
	}
	return &s3.PutObjectOutput{}, nil
}

func (u *recordingNewsImageUploader) temporaryPaths() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.paths...)
}

func (u *recordingNewsImageUploader) uploadedContentTypes() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]string(nil), u.contentTypes...)
}

// waitMirror 等待后台镜像任务完成（mirrorInFlight 清空）。
func waitMirror(t *testing.T, service *NewsService, sourceKey string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		service.mirrorMu.Lock()
		inFlight := service.mirrorInFlight[sourceKey]
		service.mirrorMu.Unlock()
		if !inFlight {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("background mirror for %s did not finish in time", sourceKey)
}

func TestR2NewsImageStoreSelectsPublicURLAndFolder(t *testing.T) {
	cfg := config.NewsR2Config{
		AccountID: "account", AccessKeyID: "key", SecretAccessKey: "secret", Bucket: "images",
		PublicBaseURL: "https://r2.example.com/", CDNBaseURL: "https://cdn.example.com/", Folder: "/astro-momo/news/",
	}
	store := newR2NewsImageStore(nil, cfg)
	if store.publicBaseURL != "https://cdn.example.com" || store.folder != "astro-momo/news" {
		t.Fatalf("unexpected CDN configuration: %+v", store)
	}

	cfg.CDNBaseURL = ""
	cfg.Folder = ""
	store = newR2NewsImageStore(nil, cfg)
	if store.publicBaseURL != "https://r2.example.com" || store.folder != "news" {
		t.Fatalf("unexpected fallback configuration: %+v", store)
	}
}

func TestNewsServiceUsesIndependentImageMirrorTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<rss><channel><item><title>Slow Mirror</title><link>https://truckersmp.com/blog/slow</link><guid>slow</guid><pubDate>Tue, 10 Nov 2026 10:29:52 +0000</pubDate><enclosure url="https://static.truckersmp.com/cover.png"/></item></channel></rss>`))
	}))
	defer server.Close()

	service := NewNewsService(external.New(time.Second, 0, 0, 1000), newsMemoryCache{}, config.NewsConfig{
		Sources: []config.NewsSourceConfig{{Key: "truckersmp", Name: "TruckersMP", URL: server.URL}},
	})
	service.feedTimeout = 100 * time.Millisecond
	service.imageMirrorTimeout = 2 * time.Second
	service.images = newsImageStoreFunc(func(ctx context.Context, _ string) (string, error) {
		select {
		case <-time.After(200 * time.Millisecond):
			return "https://cdn.example.com/news/cover.png", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	})

	items, err := service.List(context.Background(), "truckersmp", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("unexpected items: %+v", items)
	}
	waitMirror(t, service, "truckersmp")
	var cached []models.NewsItem
	if hit, err := service.cache.GetJSON(context.Background(), service.cachePrefix+"truckersmp", &cached); err != nil || !hit {
		t.Fatalf("cache not updated after mirror: hit=%v err=%v", hit, err)
	}
	if len(cached) != 1 || cached[0].Image != "https://cdn.example.com/news/cover.png" {
		t.Fatalf("unexpected mirrored cache: %+v", cached)
	}
}

func TestNewsServiceMirrorsAllImagesAndRemovesTemporaryFiles(t *testing.T) {
	jpeg := []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01cover")
	png := []byte("\x89PNG\r\n\x1a\ninline")
	avif := []byte("\x00\x00\x00\x18ftypmif1\x00\x00\x00\x00mif1avif")
	feedCalls := 0
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed":
			feedCalls++
			_, _ = w.Write([]byte(`<rss><channel><item><title>R2 News</title><link>https://truckersmp.com/blog/r2</link><guid>r2</guid><pubDate>Tue, 10 Nov 2026 10:29:52 +0000</pubDate><enclosure url="` + server.URL + `/cover.jpg"/><description><![CDATA[<p>Summary</p><img src="` + server.URL + `/inline.png"><img src="` + server.URL + `/inline.png"><img src="` + server.URL + `/hero.avif">]]></description></item></channel></rss>`))
		case "/cover.jpg":
			_, _ = w.Write(jpeg)
		case "/inline.png":
			_, _ = w.Write(png)
		case "/hero.avif":
			_, _ = w.Write(avif)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	uploader := &recordingNewsImageUploader{}
	service := NewNewsService(external.New(time.Second, 0, 0, 1000), newsMemoryCache{}, config.NewsConfig{
		Sources: []config.NewsSourceConfig{{Key: "truckersmp", Name: "TruckersMP", URL: server.URL + "/feed"}},
	})
	service.images = &r2NewsImageStore{
		client: external.New(time.Second, 0, 0, 1000), uploader: uploader,
		bucket: "news-images", folder: "astro-momo/news", publicBaseURL: "https://cdn.example.com",
	}
	service.cachePrefix = "news:r2:"

	items, err := service.List(context.Background(), "truckersmp", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("unexpected items: %+v", items)
	}
	waitMirror(t, service, "truckersmp")
	var cached []models.NewsItem
	if hit, err := service.cache.GetJSON(context.Background(), service.cachePrefix+"truckersmp", &cached); err != nil || !hit {
		t.Fatalf("cache not updated after mirror: hit=%v err=%v", hit, err)
	}
	items = cached
	if strings.Contains(items[0].Content, server.URL) || strings.Count(items[0].Content, "https://cdn.example.com/astro-momo/news/") != 3 || !strings.Contains(items[0].Content, ".png") || !strings.Contains(items[0].Content, ".avif") {
		t.Fatalf("content images were not mirrored: %s", items[0].Content)
	}
	if !strings.Contains(strings.Join(uploader.uploadedContentTypes(), ","), "image/avif") {
		t.Fatalf("AVIF content type was not uploaded: %v", uploader.uploadedContentTypes())
	}
	if items[0].Link != "https://truckersmp.com/blog/r2" {
		t.Fatalf("original article link changed: %s", items[0].Link)
	}
	if paths := uploader.temporaryPaths(); len(paths) != 3 {
		t.Fatalf("upload calls = %d, want 3 unique images", len(paths))
	} else {
		for _, path := range paths {
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("temporary file still exists: %s", path)
			}
		}
	}

	if _, err := service.List(context.Background(), "truckersmp", 10); err != nil {
		t.Fatal(err)
	}
	if feedCalls != 1 || len(uploader.temporaryPaths()) != 3 {
		t.Fatalf("cached response downloaded images again: feed=%d uploads=%d", feedCalls, len(uploader.temporaryPaths()))
	}
}

func TestNewsServiceKeepsOriginalImagesWhenMirrorFails(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed":
			_, _ = w.Write([]byte(`<rss><channel><item><title>R2 News</title><link>https://truckersmp.com/blog/r2</link><guid>r2</guid><pubDate>Tue, 10 Nov 2026 10:29:52 +0000</pubDate><description><![CDATA[<img src="` + server.URL + `/image.png">]]></description></item></channel></rss>`))
		case "/image.png":
			_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nimage"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	uploader := &recordingNewsImageUploader{fail: true}
	service := NewNewsService(external.New(time.Second, 0, 0, 1000), newsMemoryCache{}, config.NewsConfig{
		Sources: []config.NewsSourceConfig{{Key: "truckersmp", Name: "TruckersMP", URL: server.URL + "/feed"}},
	})
	service.images = &r2NewsImageStore{
		client: external.New(time.Second, 0, 0, 1000), uploader: uploader,
		bucket: "news-images", folder: "news", publicBaseURL: "https://cdn.example.com",
	}

	items, err := service.List(context.Background(), "truckersmp", 10)
	if err != nil {
		t.Fatalf("mirror failure must not fail the whole source: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	if !strings.Contains(items[0].Content, server.URL+"/image.png") {
		t.Fatalf("original image URL must be kept on mirror failure: %s", items[0].Content)
	}
	for _, path := range uploader.temporaryPaths() {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("temporary file still exists after failed upload: %s", path)
		}
	}
}
