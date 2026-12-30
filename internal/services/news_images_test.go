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

func (f newsImageStoreFunc) Mirror(ctx context.Context, sourceURL string, _ map[string]bool) (string, error) {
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

func TestSCSBodyImagesMirrorBothSizesAndDeduplicate(t *testing.T) {
	const base = "https://blogger.googleusercontent.com/img/b/asset/"
	const full = base + "s1920/03.jpg"
	const preview = base + "s960/03.jpg"
	const cdn = "https://cdn.example.com/news/"
	const photo = `<a href="` + full + `"><img width="320" alt="峡谷" src="` + base + `s320/03.jpg"></a>`
	const small = `<a href="` + base + `s948/header.png"><img src="` + base + `w640-h108/header.png"></a>`
	const link = `<a href="https://store.steampowered.com/app/123"><img src="` + cdn + `store.jpg"></a>`
	store := newMemoryNewsStore()
	s := NewNewsService(nil, nil, store, 0, config.NewsConfig{})
	s.imagePrefix = cdn
	var mu sync.Mutex
	calls := map[string]int{}
	s.images = newsImageStoreFunc(func(_ context.Context, src string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		calls[src]++
		switch src {
		case full:
			return cdn + "full.jpg", nil
		case preview:
			return cdn + "preview.jpg", nil
		case base + "s948/header.png":
			return cdn + "header.png", nil
		default:
			t.Errorf("unexpected URL %q", src)
			return "", context.Canceled
		}
	})
	items := []models.NewsItem{{Source: "scs", Image: full, Content: photo + photo + small + link}}
	s.mirrorImages(context.Background(), items)
	content := items[0].Content
	if items[0].Image != cdn+"full.jpg" || strings.Count(content, `href="`+cdn+`full.jpg"`) != 2 || strings.Count(content, `src="`+cdn+`preview.jpg"`) != 2 || strings.Count(content, `loading="lazy"`) != 3 || strings.Count(content, cdn+"header.png") != 2 || !strings.Contains(content, `alt="峡谷"`) || !strings.Contains(content, `href="https://store.steampowered.com/app/123"`) {
		t.Fatalf("unexpected mirrored article: %+v", items[0])
	}
	s.mirrorImages(context.Background(), items)
	if len(calls) != 3 || calls[full] != 1 || calls[preview] != 1 || calls[base+"s948/header.png"] != 1 || items[0].Content != content {
		t.Fatalf("unexpected repeated uploads or markup changes: %v", calls)
	}
}

func TestSCSBodyReusesStoredCoverByContent(t *testing.T) {
	data := []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01cover")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(data)
	}))
	defer server.Close()
	uploader := &recordingNewsImageUploader{}
	store := &r2NewsImageStore{client: external.New(time.Second, 0, 0, 1000), uploader: uploader, folder: "news", publicBaseURL: "https://cdn.example.com"}
	s := NewNewsService(nil, nil, newMemoryNewsStore(), 0, config.NewsConfig{})
	s.images, s.imagePrefix = store, "https://cdn.example.com/news/"
	items := []models.NewsItem{{Source: "scs", Image: server.URL + "/cover.jpg"}}
	s.mirrorImages(context.Background(), items)
	cover := items[0].Image
	items[0].Content = `<img src="` + server.URL + `/another-url.jpg">`
	s.mirrorImages(context.Background(), items)
	if !strings.HasPrefix(cover, s.imagePrefix) || !strings.Contains(items[0].Content, cover) || len(uploader.temporaryPaths()) != 1 {
		t.Fatalf("expected one upload for the same content: %+v, uploads %d", items, len(uploader.temporaryPaths()))
	}
}

func TestSCSBodyWaitsForCoverAndResumesAfterInterruptedBatch(t *testing.T) {
	const cdn = "https://cdn.example.com/news/"
	const full = "https://blogger.googleusercontent.com/s1920/interrupt.jpg"
	const body = `<a href="` + full + `"><img src="` + cdn + `old.jpg"></a>`
	store := newMemoryNewsStore()
	store.items["scs"] = []models.NewsItem{{ID: "pending", Source: "scs", Image: cdn + "cover.jpg", Content: body}}
	s := NewNewsService(nil, nil, store, 0, config.NewsConfig{})
	s.imagePrefix = cdn
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.images = newsImageStoreFunc(func(_ context.Context, url string) (string, error) {
		if !store.selected["pending"] {
			t.Error("body upload started before the cover was selected")
		}
		if url == full {
			cancel()
			return "", context.Canceled
		}
		return cdn + "preview.jpg", nil
	})
	s.backfillMirroredImages(ctx)
	store.selected["pending"] = true
	s.backfillMirroredImages(ctx)
	s.images = newsImageStoreFunc(func(_ context.Context, url string) (string, error) {
		if url != full {
			t.Errorf("unexpected retry: %s", url)
		}
		return cdn + "original.jpg", nil
	})
	s.backfillMirroredImages(context.Background())
	if content := store.items["scs"][0].Content; !strings.Contains(content, cdn+"preview.jpg") || !strings.Contains(content, cdn+"original.jpg") {
		t.Fatalf("interrupted backfill: %s", content)
	}
}

func TestSCSBodyBackfillRetriesOnlyFailedImages(t *testing.T) {
	const full = "https://blogger.googleusercontent.com/img/b/history/s1920/01.jpg"
	const preview = "https://blogger.googleusercontent.com/img/b/history/s960/01.jpg"
	const cdn = "https://cdn.example.com/news/"
	const body = `<p>Stored text</p><a href="` + full + `"><img src="` + cdn + `old.jpg"/></a>`
	store := newMemoryNewsStore()
	store.items["scs"] = []models.NewsItem{{ID: "archived", Source: "scs", Image: cdn + "banner.jpg", Content: body}}
	store.selected["archived"] = true
	store.items["truckersmp"] = []models.NewsItem{{ID: "other", Source: "truckersmp", Content: body}}
	s := NewNewsService(nil, nil, store, 0, config.NewsConfig{})
	s.imagePrefix = cdn
	clearCooldown := func() {
		mirrorFailMu.Lock()
		defer mirrorFailMu.Unlock()
		delete(mirrorFailCache, full)
		delete(mirrorFailCache, preview)
	}
	t.Cleanup(clearCooldown)
	var mu sync.Mutex
	calls := map[string]int{}
	s.images = newsImageStoreFunc(func(_ context.Context, src string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		calls[src]++
		if calls[src] == 1 {
			return "", errors.New("temporary failure")
		}
		switch src {
		case preview:
			return cdn + "preview.jpg", nil
		case full:
			return cdn + "original.jpg", nil
		default:
			t.Errorf("unexpected upload %s", src)
			return "", context.Canceled
		}
	})
	s.backfillMirroredImages(context.Background())
	if !strings.Contains(store.items["scs"][0].Content, cdn+"old.jpg") {
		t.Fatal("failed preview replaced a working image")
	}
	for range 3 {
		clearCooldown()
		s.backfillMirroredImages(context.Background())
	}
	item := store.items["scs"][0]
	if calls[full] != 2 || calls[preview] != 2 || len(calls) != 2 || !strings.Contains(item.Content, `href="`+cdn+`original.jpg"`) || !strings.Contains(item.Content, `src="`+cdn+`preview.jpg"`) || !strings.Contains(item.Content, "Stored text") || item.Image != cdn+"banner.jpg" || store.items["truckersmp"][0].Content != body {
		t.Fatalf("unexpected backfill: %+v, calls = %v", item, calls)
	}
}

func TestNewsServiceUsesIndependentImageMirrorTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<rss><channel><item><title>Slow Mirror</title><link>https://truckersmp.com/blog/slow</link><guid>slow</guid><pubDate>Tue, 10 Nov 2026 10:29:52 +0000</pubDate><enclosure url="https://static.truckersmp.com/cover.png"/></item></channel></rss>`))
	}))
	defer server.Close()

	service := NewNewsService(external.New(time.Second, 0, 0, 1000), newsMemoryCache{}, newMemoryNewsStore(), 0, config.NewsConfig{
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

	if err := service.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	items, err := service.List(context.Background(), "truckersmp", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("unexpected items: %+v", items)
	}
	if len(items) != 1 || items[0].Image != "https://cdn.example.com/news/cover.png" {
		t.Fatalf("unexpected mirrored items: %+v", items)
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
	service := NewNewsService(external.New(time.Second, 0, 0, 1000), newsMemoryCache{}, newMemoryNewsStore(), 0, config.NewsConfig{
		Sources: []config.NewsSourceConfig{{Key: "truckersmp", Name: "TruckersMP", URL: server.URL + "/feed"}},
	})
	service.images = &r2NewsImageStore{
		client: external.New(time.Second, 0, 0, 1000), uploader: uploader,
		bucket: "news-images", folder: "astro-momo/news", publicBaseURL: "https://cdn.example.com",
	}
	service.cachePrefix = "news:r2:"

	if err := service.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	items, err := service.List(context.Background(), "truckersmp", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("unexpected items: %+v", items)
	}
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
	service := NewNewsService(external.New(time.Second, 0, 0, 1000), newsMemoryCache{}, newMemoryNewsStore(), 0, config.NewsConfig{
		Sources: []config.NewsSourceConfig{{Key: "truckersmp", Name: "TruckersMP", URL: server.URL + "/feed"}},
	})
	service.images = &r2NewsImageStore{
		client: external.New(time.Second, 0, 0, 1000), uploader: uploader,
		bucket: "news-images", folder: "news", publicBaseURL: "https://cdn.example.com",
	}

	if err := service.Sync(context.Background()); err != nil {
		t.Fatal(err)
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
