package services

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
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
	Mirror(context.Context, string) (string, error)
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

func (s *r2NewsImageStore) Mirror(ctx context.Context, sourceURL string) (string, error) {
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

	digest := sha256.Sum256(data)
	key := s.folder + "/" + hex.EncodeToString(digest[:]) + extension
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
	return s.publicBaseURL + "/" + key, nil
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
	sourceURLs := make(map[string]struct{})
	for _, item := range items {
		if item.Image != "" {
			sourceURLs[item.Image] = struct{}{}
		}
		contentImages, err := newsContentImages(item.Content)
		if err != nil {
			slog.WarnContext(ctx, "parse news content images failed, keeping original content", "error", err)
			continue
		}
		for _, sourceURL := range contentImages {
			sourceURLs[sourceURL] = struct{}{}
		}
	}

	mirrored := s.mirrorURLs(ctx, sourceURLs)
	if len(mirrored) == 0 {
		return
	}

	for i := range items {
		if items[i].Image != "" {
			if publicURL, ok := mirrored[items[i].Image]; ok {
				items[i].Image = publicURL
			}
		}
		content, err := replaceNewsContentImages(items[i].Content, mirrored)
		if err != nil {
			slog.WarnContext(ctx, "rewrite news content images failed, keeping original content",
				"error", err)
			continue
		}
		items[i].Content = content
	}
}

func (s *NewsService) isMirrored(raw string) bool {
	return s.imagePrefix != "" && strings.HasPrefix(raw, s.imagePrefix)
}

func (s *NewsService) mirrorURLs(ctx context.Context, sourceURLs map[string]struct{}) map[string]string {
	mirrored := make(map[string]string, len(sourceURLs))
	var mirroredMu sync.Mutex
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(4)
	for sourceURL := range sourceURLs {
		if groupCtx.Err() != nil {
			break
		}
		if s.isMirrored(sourceURL) || mirrorURLFailedRecently(sourceURL) {
			continue
		}
		group.Go(func() error {
			publicURL, err := s.images.Mirror(groupCtx, sourceURL)
			if err != nil {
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

func newsContentImages(content string) ([]string, error) {
	nodes, err := parseNewsContent(content)
	if err != nil {
		return nil, err
	}
	var result []string
	var walk func(*xhtml.Node)
	walk = func(node *xhtml.Node) {
		if node.Type == xhtml.ElementNode && node.Data == "img" {
			for _, attribute := range node.Attr {
				if attribute.Key == "src" {
					if sourceURL := safeHTTPURL(attribute.Val); sourceURL != "" {
						result = append(result, sourceURL)
					}
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	for _, node := range nodes {
		walk(node)
	}
	return result, nil
}

func replaceNewsContentImages(content string, mirrored map[string]string) (string, error) {
	nodes, err := parseNewsContent(content)
	if err != nil {
		return "", err
	}
	var walk func(*xhtml.Node) error
	walk = func(node *xhtml.Node) error {
		if node.Type == xhtml.ElementNode && node.Data == "img" {
			for i, attribute := range node.Attr {
				if attribute.Key != "src" {
					continue
				}
				sourceURL := safeHTTPURL(attribute.Val)
				if sourceURL == "" {
					continue
				}
				// 镜像失败的图片保留原始 URL，不影响其它图片的替换。
				if publicURL, ok := mirrored[sourceURL]; ok {
					node.Attr[i].Val = publicURL
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if err := walk(child); err != nil {
				return err
			}
		}
		return nil
	}
	var output strings.Builder
	for _, node := range nodes {
		if err := walk(node); err != nil {
			return "", err
		}
		if err := xhtml.Render(&output, node); err != nil {
			return "", err
		}
	}
	return output.String(), nil
}

func parseNewsContent(content string) ([]*xhtml.Node, error) {
	return xhtml.ParseFragment(strings.NewReader(content), &xhtml.Node{
		Type: xhtml.ElementNode, Data: "body", DataAtom: atom.Body,
	})
}
