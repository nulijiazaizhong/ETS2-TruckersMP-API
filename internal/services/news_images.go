package services

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/clients/external"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/config"
	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/models"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/sync/errgroup"
)

type newsImageStore interface {
	Mirror(context.Context, string, map[string]bool) (string, error)
}

type newsImageUploader interface {
	PutObject(context.Context, *s3.PutObjectInput, ...func(*s3.Options)) (*s3.PutObjectOutput, error)
}

type r2NewsImageStore struct {
	client        *external.Client
	uploader      newsImageUploader
	bucket        string
	folder        string
	publicBaseURL string
}

func newR2NewsImageStore(client *external.Client, cfg config.NewsR2Config) *r2NewsImageStore {
	accountID := strings.TrimSpace(cfg.AccountID)
	publicBaseURL := strings.TrimSpace(cfg.PublicBaseURL)
	if cdnBaseURL := strings.TrimSpace(cfg.CDNBaseURL); cdnBaseURL != "" {
		publicBaseURL = cdnBaseURL
	}
	return &r2NewsImageStore{
		client: client,
		uploader: s3.New(s3.Options{
			Region:       "auto",
			BaseEndpoint: aws.String("https://" + accountID + ".r2.cloudflarestorage.com"),
			Credentials: credentials.NewStaticCredentialsProvider(
				strings.TrimSpace(cfg.AccessKeyID), strings.TrimSpace(cfg.SecretAccessKey), "",
			),
			UsePathStyle: true,
		}),
		bucket:        strings.TrimSpace(cfg.Bucket),
		folder:        cfg.ObjectFolder(),
		publicBaseURL: strings.TrimRight(publicBaseURL, "/"),
	}
}

func (s *r2NewsImageStore) Mirror(ctx context.Context, sourceURL string, stored map[string]bool) (string, error) {
	sourceURL = safeHTTPURL(sourceURL)
	if sourceURL == "" {
		return "", fmt.Errorf("invalid image URL")
	}
	data, err := s.client.GetBytes(ctx, sourceURL, nil)
	if err != nil {
		return "", err
	}
	if len(data) >= 32<<20 {
		return "", fmt.Errorf("image exceeds 32 MiB")
	}
	contentType := newsImageContentType(data)
	extensions := map[string]string{
		"image/jpeg": ".jpg", "image/png": ".png", "image/gif": ".gif",
		"image/webp": ".webp", "image/bmp": ".bmp", "image/avif": ".avif",
	}
	extension, ok := extensions[contentType]
	if !ok {
		return "", fmt.Errorf("unsupported image content type %q", contentType)
	}

	digest := sha256.Sum256(data)
	key := s.folder + "/" + hex.EncodeToString(digest[:]) + extension
	publicURL := s.publicBaseURL + "/" + key
	if stored[publicURL] {
		return publicURL, nil
	}
	file, err := os.CreateTemp("", "tmp-api-news-*")
	if err != nil {
		return "", err
	}
	defer func() {
		if err := file.Close(); err != nil {
			slog.WarnContext(ctx, "close temporary news image failed", "error", err)
		}
		if err := os.Remove(file.Name()); err != nil && !os.IsNotExist(err) {
			slog.WarnContext(ctx, "remove temporary news image failed", "path", file.Name(), "error", err)
		}
	}()
	if _, err := file.Write(data); err != nil {
		return "", err
	}
	if _, err := file.Seek(0, 0); err != nil {
		return "", err
	}

	if _, err := s.uploader.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s.bucket),
		Key:           aws.String(key),
		Body:          file,
		ContentLength: aws.Int64(int64(len(data))),
		ContentType:   aws.String(contentType),
		CacheControl:  aws.String("public, max-age=31536000, immutable"),
	}); err != nil {
		return "", err
	}
	return publicURL, nil
}

func newsImageContentType(data []byte) string {
	if len(data) >= 12 && string(data[4:8]) == "ftyp" {
		boxSize := int(binary.BigEndian.Uint32(data[:4]))
		if boxSize == 0 {
			boxSize = len(data)
		}
		if boxSize >= 12 && boxSize <= len(data) {
			majorBrand := string(data[8:12])
			if majorBrand == "avif" || majorBrand == "avis" {
				return "image/avif"
			}
			for offset := 16; offset+4 <= boxSize; offset += 4 {
				brand := string(data[offset : offset+4])
				if brand == "avif" || brand == "avis" {
					return "image/avif"
				}
			}
		}
	}
	return http.DetectContentType(data)
}

// mirrorImageFailureTTL 是镜像失败 URL 的进程内冷却时间：失败过的图片在短期内
// 不再重试，避免每次请求都对不可达主机（如 i.ibb.co / postimg / imgur）反复等待。
const mirrorImageFailureTTL = 30 * time.Minute

var (
	mirrorFailMu    sync.Mutex
	mirrorFailCache = map[string]time.Time{}
)

func mirrorURLFailedRecently(sourceURL string) bool {
	mirrorFailMu.Lock()
	defer mirrorFailMu.Unlock()
	deadline, ok := mirrorFailCache[sourceURL]
	return ok && time.Now().Before(deadline)
}

func markMirrorURLFailed(sourceURL string) {
	mirrorFailMu.Lock()
	defer mirrorFailMu.Unlock()
	now := time.Now()
	for url, deadline := range mirrorFailCache {
		if now.After(deadline) {
			delete(mirrorFailCache, url)
		}
	}
	mirrorFailCache[sourceURL] = now.Add(mirrorImageFailureTTL)
}

// mirrorImages 尽力把资讯图片转存到对象存储。单张图片失败不会导致整个资讯源失败：
// 失败的图片保留原始 URL（降级），并记录到冷却缓存中，短期内不再重试。
func (s *NewsService) mirrorImages(ctx context.Context, items []models.NewsItem) {
	previews := make(map[string]struct{})
	originals := make(map[string]struct{})
	stored := make(map[string]bool)
	bodies := make([]newsImageBody, len(items))
	for i, item := range items {
		if s.isMirrored(item.Image) {
			stored[item.Image] = true
		} else if item.Image != "" {
			originals[item.Image] = struct{}{}
		}
		body, err := s.parseImageBody(item)
		if err != nil {
			slog.WarnContext(ctx, "parse news content images failed, keeping original content", "error", err)
			continue
		}
		bodies[i] = body
		for _, picture := range body.pictures {
			previews[picture.preview] = struct{}{}
		}
	}

	// 预览图成功后才替换原图链接，失败时保留旧 src 和重试需要的 Blogger 地址。
	mirrored := s.mirrorURLs(ctx, previews, stored)
	for _, dst := range mirrored {
		stored[dst] = true
	}
	for _, body := range bodies {
		for _, p := range body.pictures {
			if p.full != "" && mirrored[p.preview] != "" {
				originals[p.full] = struct{}{}
			}
		}
	}
	for src := range previews {
		delete(originals, src)
	}
	for src, dst := range s.mirrorURLs(ctx, originals, stored) {
		mirrored[src] = dst
	}

	for i := range items {
		if items[i].Image != "" {
			if publicURL, ok := mirrored[items[i].Image]; ok {
				items[i].Image = publicURL
			}
		}
		content, err := bodies[i].rewrite(mirrored)
		if err != nil {
			slog.WarnContext(ctx, "rewrite news content images failed, keeping original content", "error", err)
		} else if content != "" {
			items[i].Content = content
		}
	}
}

func (s *NewsService) isMirrored(raw string) bool {
	return s.imagePrefix != "" && strings.HasPrefix(raw, s.imagePrefix)
}

func (s *NewsService) mirrorURLs(ctx context.Context, sourceURLs map[string]struct{}, stored map[string]bool) map[string]string {
	mirrored := make(map[string]string, len(sourceURLs))
	var mirroredMu sync.Mutex
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(4)
	for sourceURL := range sourceURLs {
		if groupCtx.Err() != nil {
			break
		}
		if s.images == nil || s.isMirrored(sourceURL) {
			mirroredMu.Lock()
			mirrored[sourceURL] = sourceURL
			mirroredMu.Unlock()
			continue
		}
		if mirrorURLFailedRecently(sourceURL) {
			continue
		}
		group.Go(func() error {
			publicURL, err := s.images.Mirror(groupCtx, sourceURL, stored)
			if err != nil {
				if groupCtx.Err() != nil || errors.Is(err, external.ErrRateLimitWait) {
					return err
				}
				markMirrorURLFailed(sourceURL)
				slog.WarnContext(ctx, "mirror news image failed, keeping original URL",
					"source_url", sourceURL, "error", err)
				return nil
			}
			mirroredMu.Lock()
			mirrored[sourceURL] = publicURL
			mirroredMu.Unlock()
			return nil
		})
	}
	_ = group.Wait()
	return mirrored
}

type newsImageBody struct {
	nodes    []*xhtml.Node
	pictures []newsPicture
}

type newsPicture struct {
	img, anchor   *xhtml.Node
	preview, full string
}

func (s *NewsService) parseImageBody(item models.NewsItem) (newsImageBody, error) {
	root := &xhtml.Node{Type: xhtml.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := xhtml.ParseFragment(strings.NewReader(item.Content), root)
	if err != nil {
		return newsImageBody{}, err
	}
	body := newsImageBody{nodes: nodes}
	for _, n := range nodes {
		root.AppendChild(n)
	}
	for img := range root.Descendants() {
		if img.Type != xhtml.ElementNode || img.DataAtom != atom.Img {
			continue
		}
		src := safeHTTPURL(newsAttr(img, "src"))
		if src == "" {
			continue
		}
		p := newsPicture{img: img, preview: src}
		if item.Source == "scs" && img.Parent.DataAtom == atom.A {
			full := bloggerImageLink(newsAttr(img.Parent, "href"))
			if preview := scsPreviewURL(full); preview != "" {
				p.anchor, p.full = img.Parent, full
				if !s.isMirrored(src) || newsAttr(img, "loading") != "lazy" {
					p.preview = preview
				}
			}
		}
		body.pictures = append(body.pictures, p)
	}
	return body, nil
}

func (body newsImageBody) rewrite(mirrored map[string]string) (string, error) {
	changed := false
	for _, p := range body.pictures {
		preview := mirrored[p.preview]
		if preview == "" {
			continue
		}
		if preview != newsAttr(p.img, "src") {
			setNewsAttr(p.img, "src", preview)
			changed = true
		}
		if p.anchor != nil {
			if newsAttr(p.img, "loading") != "lazy" {
				setNewsAttr(p.img, "loading", "lazy")
				changed = true
			}
			if full := mirrored[p.full]; full != "" && full != p.full {
				setNewsAttr(p.anchor, "href", full)
				changed = true
			}
		}
	}
	if !changed {
		return "", nil
	}
	var output strings.Builder
	for _, node := range body.nodes {
		if err := xhtml.Render(&output, node); err != nil {
			return "", err
		}
	}
	return output.String(), nil
}

func setNewsAttr(node *xhtml.Node, key, value string) {
	for i := range node.Attr {
		if node.Attr[i].Key == key {
			node.Attr[i].Val = value
			return
		}
	}
	node.Attr = append(node.Attr, xhtml.Attribute{Key: key, Val: value})
}
