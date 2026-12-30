package services

import (
	"html"
	"net/url"
	"regexp"
	"strings"

	models "backend-yonathan/src/models"
	"backend-yonathan/src/pkg/constants"
	"backend-yonathan/src/pkg/sanitizer"

	xhtml "golang.org/x/net/html"
)

var (
	imageExtension  = regexp.MustCompile(`(?i)\.(jpe?g|png|gif|webp|avif|svg)$`)
	imageSeparators = regexp.MustCompile(`[_.\s-]+`)
	opaqueImageName = regexp.MustCompile(`(?i)^([0-9a-f]{20,}|[0-9a-f-]{36}(-w640)?|[0-9]+|(img|dsc|pxl)[_-]?[0-9]+)$`)
)

type contentImage struct {
	src, alt string
}

// Never derive descriptions from signed query parameters or storage identifiers.
func fallbackImageAlt(src, title string) string {
	u, err := url.Parse(src)
	if err != nil {
		return title
	}
	name := u.Path[strings.LastIndexByte(u.Path, '/')+1:]
	if !imageExtension.MatchString(name) {
		return title
	}
	stem := imageExtension.ReplaceAllString(name, "")
	if opaqueImageName.MatchString(stem) {
		return title
	}
	if text := strings.TrimSpace(imageSeparators.ReplaceAllString(stem, " ")); text != "" {
		return text
	}
	return title
}

func galleryCover(item models.Experience) contentImage {
	for i, raw := range item.ImageURLs {
		src := strings.TrimSpace(raw)
		if src == "" {
			continue
		}
		alt := fallbackImageAlt(src, item.Title)
		if i < len(item.ImageAlts) && strings.TrimSpace(item.ImageAlts[i]) != "" {
			alt = item.ImageAlts[i]
		}
		return contentImage{src, alt}
	}
	return contentImage{}
}

func contentCover(item models.Experience) contentImage {
	if cover := galleryCover(item); cover.src != "" {
		return cover
	}
	_, cover := bodyImages(item.Body, item.Title, false)
	return cover
}

// Read src and alt from the same element, regardless of quoting or attribute order.
// When rendering, only rewrite tags missing alt. An explicit empty alt is decorative.
func bodyImages(body, title string, render bool) (string, contentImage) {
	var first contentImage
	var out strings.Builder
	offset, copied, headingStart := 0, 0, 0
	context := title
	z := xhtml.NewTokenizer(strings.NewReader(body))
	for {
		kind := z.Next()
		if kind == xhtml.ErrorToken {
			if copied == 0 {
				return body, first
			}
			out.WriteString(body[copied:])
			return out.String(), first
		}
		start := offset
		offset += len(z.Raw())
		if kind != xhtml.StartTagToken && kind != xhtml.SelfClosingTagToken && kind != xhtml.EndTagToken {
			continue
		}
		token := z.Token()
		switch token.Data {
		case "h1", "h2", "h3", "h4", "h5", "h6":
			if kind == xhtml.StartTagToken {
				headingStart = offset
			} else if kind == xhtml.EndTagToken && headingStart > 0 {
				if section := cleanAlt(body[headingStart:start]); section != "" {
					context = section
				}
				headingStart = 0
			}
		case "img":
			if kind == xhtml.EndTagToken {
				continue
			}
			img, hasAlt := readImage(token, context)
			if img.src != "" && first.src == "" {
				first = img
				if !render {
					return body, first
				}
			}
			if render && !hasAlt {
				out.WriteString(body[copied:start])
				token.Attr = append(token.Attr, xhtml.Attribute{Key: "alt", Val: img.alt})
				out.WriteString(token.String())
				copied = offset
			}
		}
	}
}

func cleanAlt(text string) string {
	return html.UnescapeString(sanitizer.SanitizePlainText(text, constants.MaxImageAltLength))
}

func readImage(token xhtml.Token, title string) (contentImage, bool) {
	var img contentImage
	hasAlt := false
	for _, attr := range token.Attr {
		switch attr.Key {
		case "src":
			img.src = strings.TrimSpace(attr.Val)
		case "alt":
			img.alt, hasAlt = attr.Val, true
		}
	}
	if !hasAlt {
		img.alt = fallbackImageAlt(img.src, title)
	}
	return img, hasAlt
}

// Filter URL and description together so a rejected URL cannot shift the captions.
func normalizeImages(urls, alts []string) ([]string, []string) {
	valid := make([]string, 0, min(len(urls), constants.MaxImageURLCount))
	var descriptions []string
	prefix := constants.GCSURLPrefix()
	for i, raw := range urls {
		u := strings.TrimSpace(raw)
		if !sanitizer.IsValidURL(u) {
			continue
		}
		if prefix != "" && strings.HasPrefix(u, prefix) {
			u = stripQueryParams(u)
		}
		valid = append(valid, u)
		if alts != nil {
			alt := ""
			if i < len(alts) {
				alt = cleanAlt(alts[i])
			}
			descriptions = append(descriptions, alt)
		}
		if len(valid) == constants.MaxImageURLCount {
			break
		}
	}
	return valid, descriptions
}

// Older clients omit imageAlts on update. Keep descriptions for retained URLs.
func updatedImageAlts(existing models.Experience, p experiencePayload) []string {
	if p.ImageAlts != nil || len(existing.ImageAlts) == 0 {
		return p.ImageAlts
	}
	byURL := make(map[string]string)
	for i, src := range existing.ImageURLs {
		if i < len(existing.ImageAlts) {
			byURL[src] = existing.ImageAlts[i]
		}
	}
	alts := make([]string, len(p.ImageURLs))
	for i, src := range p.ImageURLs {
		alts[i] = byURL[src]
	}
	return alts
}
