package scraper

import (
	"html"
	"net/url"
	"regexp"
	"strings"
)

// PageMetadata contains structured data extracted from an HTML document.
type PageMetadata struct {
	URL         string   `json:"url"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Image       string   `json:"image"`
	SiteName    string   `json:"siteName,omitempty"`
	Links       []string `json:"links,omitempty"`
	Excerpt     string   `json:"excerpt,omitempty"`
}

var (
	reScriptStyle = regexp.MustCompile(`(?is)<(script|style|noscript|svg)[^>]*>.*?</(script|style|noscript|svg)>`)
	reTitle       = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	reMetaTag     = regexp.MustCompile(`(?is)<meta\s+([^>]+)>`)
	reLinkTag     = regexp.MustCompile(`(?is)<a\s+[^>]*href\s*=\s*["']([^"'#]+)["'][^>]*>`)
	reImgTag      = regexp.MustCompile(`(?is)<img\s+[^>]*src\s*=\s*["']([^"']+)["'][^>]*>`)
	reAttr        = regexp.MustCompile(`(?is)([a-zA-Z0-9_:\-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>` + "`" + `]+))`)
	reStripTags   = regexp.MustCompile(`(?s)<[^>]+>`)
	reMultiSpace  = regexp.MustCompile(`\s+`)
)

// ExtractHTMLMetadata parses title, OpenGraph/Twitter image, description, links, and excerpt from HTML.
func ExtractHTMLMetadata(rawHTML, pageURL string) PageMetadata {
	meta := PageMetadata{URL: pageURL}
	cleaned := reScriptStyle.ReplaceAllString(rawHTML, " ")

	if m := reTitle.FindStringSubmatch(cleaned); len(m) > 1 {
		meta.Title = cleanText(m[1])
	}

	for _, match := range reMetaTag.FindAllStringSubmatch(cleaned, -1) {
		attrs := parseAttrs(match[1])
		prop := strings.ToLower(firstNonEmpty(attrs["property"], attrs["name"], attrs["itemprop"]))
		content := cleanText(attrs["content"])
		if prop == "" || content == "" {
			continue
		}
		switch prop {
		case "og:title", "twitter:title":
			if meta.Title == "" || prop == "og:title" {
				meta.Title = content
			}
		case "og:description", "twitter:description", "description":
			if meta.Description == "" || prop == "og:description" {
				meta.Description = content
			}
		case "og:image", "og:image:secure_url", "twitter:image", "twitter:image:src":
			if meta.Image == "" {
				meta.Image = resolveURL(pageURL, content)
			}
		case "og:site_name":
			meta.SiteName = content
		}
	}

	if meta.Image == "" {
		for _, m := range reImgTag.FindAllStringSubmatch(cleaned, 10) {
			u := resolveURL(pageURL, strings.TrimSpace(m[1]))
			if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
				meta.Image = u
				break
			}
		}
	}

	seenLinks := make(map[string]bool)
	for _, m := range reLinkTag.FindAllStringSubmatch(cleaned, 40) {
		u := resolveURL(pageURL, strings.TrimSpace(m[1]))
		if (strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")) && !seenLinks[u] {
			seenLinks[u] = true
			meta.Links = append(meta.Links, u)
			if len(meta.Links) >= 8 {
				break
			}
		}
	}

	bodyText := cleanText(reStripTags.ReplaceAllString(cleaned, " "))
	if len(bodyText) > 900 {
		bodyText = bodyText[:900] + "..."
	}
	meta.Excerpt = bodyText
	return meta
}

func parseAttrs(raw string) map[string]string {
	out := make(map[string]string)
	for _, m := range reAttr.FindAllStringSubmatch(raw, -1) {
		k := strings.ToLower(m[1])
		v := firstNonEmpty(m[2], m[3], m[4])
		out[k] = v
	}
	return out
}

func cleanText(s string) string {
	s = html.UnescapeString(s)
	s = reMultiSpace.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func resolveURL(baseStr, refStr string) string {
	if refStr == "" {
		return ""
	}
	if strings.HasPrefix(refStr, "//") {
		return "https:" + refStr
	}
	b, err := url.Parse(baseStr)
	if err != nil {
		return refStr
	}
	r, err := url.Parse(refStr)
	if err != nil {
		return refStr
	}
	return b.ResolveReference(r).String()
}
