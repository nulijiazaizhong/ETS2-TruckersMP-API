package services

import (
	"cmp"
	"context"
	"log/slog"
	"math"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/models"
	xhtml "golang.org/x/net/html"
)

func (s *NewsService) backfillSCSCovers(ctx context.Context, feed []models.NewsItem) error {
	pending, err := s.repo.PendingSCSCovers(ctx)
	if err != nil || len(pending) == 0 {
		return err
	}
	covers := make(map[string]string, len(feed))
	for _, item := range feed {
		if strings.Contains(item.Content, "<img ") {
			covers[item.ID] = item.Image
		}
	}
	uploads := make(map[string]struct{})
	for _, item := range pending {
		image := covers[item.ID]
		if image == "" {
			image = scsCover(item.Content)
		}
		covers[item.ID] = cmp.Or(image, item.Image)
		if s.images != nil && image != "" && image != item.Image && !s.isMirrored(image) {
			uploads[image] = struct{}{}
		}
	}
	var mirrored map[string]string
	if len(uploads) > 0 {
		mirrorCtx, cancel := context.WithTimeout(ctx, s.imageMirrorTimeout)
		mirrored = s.mirrorURLs(mirrorCtx, uploads, nil)
		cancel()
	}
	var firstErr error
	for _, item := range pending {
		image := covers[item.ID]
		if _, requested := uploads[image]; requested {
			image = mirrored[image]
			if image == "" {
				continue
			}
		}
		if err := s.repo.UpdateSCSCover(ctx, item.ID, image); err != nil {
			slog.WarnContext(ctx, "update SCS cover failed", "id", item.ID, "error", err)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func scsCover(content string) string {
	doc, err := xhtml.Parse(strings.NewReader(content))
	if err != nil {
		return ""
	}
	var original, preview, best, bestSrc, large string
	bestDistance, srcDistance, largestSize := math.Inf(1), math.Inf(1), 0
	var walk func(*xhtml.Node, string)
	walk = func(node *xhtml.Node, link string) {
		if node.Type == xhtml.ElementNode {
			if skippedHTMLTags[node.Data] {
				return
			}
			switch node.Data {
			case "a":
				link = bloggerImageLink(newsAttr(node, "href"))
			case "img":
				src := safeHTTPURL(newsAttr(node, "src"))
				if src == "" {
					return
				}
				original = cmp.Or(original, link)
				preview = cmp.Or(preview, src)
				width, _ := strconv.Atoi(newsAttr(node, "data-original-width"))
				height, _ := strconv.Atoi(newsAttr(node, "data-original-height"))
				if width > 0 && height > 0 {
					ratio := float64(width) / float64(height)
					distance := math.Abs(ratio - 16.0/9)
					if width >= 1280 && ratio >= 1.6 && ratio <= 2 {
						if link != "" && distance < bestDistance {
							best, bestDistance = link, distance
						} else if distance < srcDistance {
							bestSrc, srcDistance = src, distance
						}
					}
				} else if link != "" {
					// 历史正文已移除原始宽高，只能从 Blogger 的 /s1920/ 等路径估计尺寸。
					size, _ := strconv.Atoi(strings.TrimPrefix(path.Base(path.Dir(link)), "s"))
					if size >= 1280 && size > largestSize {
						large, largestSize = link, size
					}
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child, link)
		}
	}
	walk(doc, "")
	return cmp.Or(best, large, bestSrc, original, preview)
}

func newsAttr(node *xhtml.Node, key string) string {
	for _, attr := range node.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}
	return ""
}

func scsPreviewURL(original string) string {
	u, err := url.Parse(original)
	if err != nil {
		return ""
	}
	parts := strings.Split(u.EscapedPath(), "/")
	if len(parts) < 3 {
		return ""
	}
	size, ok := strings.CutPrefix(parts[len(parts)-2], "s")
	pixels, err := strconv.Atoi(size)
	if !ok || err != nil || pixels < 0 {
		return ""
	}
	if pixels > 0 && pixels <= 960 {
		return original
	}
	parts[len(parts)-2] = "s960"
	u.RawPath = strings.Join(parts, "/")
	u.Path, _ = url.PathUnescape(u.RawPath)
	return u.String()
}

func bloggerImageLink(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host != "blogger.googleusercontent.com" && !strings.HasSuffix(host, ".bp.blogspot.com") {
		return ""
	}
	switch strings.ToLower(path.Ext(u.Path)) {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".avif":
		return u.String()
	}
	return ""
}
