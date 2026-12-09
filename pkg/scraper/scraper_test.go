package scraper

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExtractHTMLMetadata(t *testing.T) {
	raw := `<!doctype html>
<html>
<head>
  <title>Ignored Title</title>
  <meta property="og:title" content="OpenUI Lang Docs &amp; Spec" />
  <meta property="og:description" content="Build generative terminal UIs." />
  <meta property="og:image" content="/assets/banner.png" />
</head>
<body>
  <script>var secret = "skip";</script>
  <h1>Welcome</h1>
  <p>Hello world from OpenUI.</p>
  <a href="https://example.com/docs">Docs</a>
</body>
</html>`
	meta := ExtractHTMLMetadata(raw, "https://openui.com/guide")
	if meta.Title != "OpenUI Lang Docs & Spec" {
		t.Fatalf("unexpected title: %q", meta.Title)
	}
	if meta.Image != "https://openui.com/assets/banner.png" {
		t.Fatalf("expected resolved og:image, got %q", meta.Image)
	}
	if strings.Contains(meta.Excerpt, "secret") || !strings.Contains(meta.Excerpt, "Hello world") {
		t.Fatalf("unexpected excerpt: %q", meta.Excerpt)
	}
	if len(meta.Links) != 1 || meta.Links[0] != "https://example.com/docs" {
		t.Fatalf("unexpected links: %#v", meta.Links)
	}
}

func TestExecuteToolsAndEnrichPrompt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/top/anime"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"title":    "Frieren",
						"url":      "https://myanimelist.net/anime/52991",
						"score":    9.34,
						"episodes": 28,
						"year":     2023,
						"synopsis": "An elven mage reflects on time.",
						"images":   map[string]any{"jpg": map[string]any{"large_image_url": "https://cdn.example.com/frieren.jpg"}},
						"genres":   []map[string]any{{"name": "Fantasy"}},
					},
				},
			})
		case strings.HasPrefix(r.URL.Path, "/search/repositories"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{
						"full_name":        "charmbracelet/bubbletea",
						"html_url":         "https://github.com/charmbracelet/bubbletea",
						"description":      "A powerful little TUI framework",
						"language":         "Go",
						"stargazers_count": 30000,
						"forks_count":      900,
						"owner":            map[string]any{"avatar_url": "https://avatars.example.com/charm.png"},
					},
				},
			})
		case r.URL.Path == "/repos/charmbracelet/bubbletea":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"full_name":         "charmbracelet/bubbletea",
				"description":       "A powerful little TUI framework",
				"html_url":          "https://github.com/charmbracelet/bubbletea",
				"language":          "Go",
				"stargazers_count":  30000,
				"forks_count":       900,
				"open_issues_count": 42,
				"license":           map[string]any{"spdx_id": "MIT"},
				"owner":             map[string]any{"login": "charmbracelet", "avatar_url": "https://avatars.example.com/charm.png"},
			})
		case r.URL.Path == "/page":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<meta property="og:title" content="Test Page"><meta property="og:image" content="https://img.example.com/p.png"><p>Scraped body</p>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient()
	c.JikanBase = srv.URL
	c.GitHubAPIBase = srv.URL
	c.GitHubSearchURL = srv.URL + "/search/repositories"

	res := c.EnrichPrompt(context.Background(), "top latest anime and check "+srv.URL+"/page")
	if len(res.Sources) != 1 || res.Sources[0] != "scrape_url" {
		t.Fatalf("expected explicit URL to isolate scrape_url without unrelated domain search, got %v", res.Sources)
	}
	if !strings.Contains(res.FormatContext(), "Test Page") {
		t.Fatalf("expected scraped page title in context")
	}

	resAnime := c.EnrichPrompt(context.Background(), "top latest anime")
	if len(resAnime.Sources) != 1 || resAnime.Sources[0] != "jikan_top_anime" {
		t.Fatalf("expected jikan_top_anime source, got %v", resAnime.Sources)
	}
	if !strings.Contains(resAnime.FormatContext(), "https://cdn.example.com/frieren.jpg") {
		t.Fatalf("expected jikan poster in context")
	}

	resGH := c.EnrichPrompt(context.Background(), "build an interactive summary card for https://github.com/charmbracelet/bubbletea")
	if len(resGH.Sources) != 1 || resGH.Sources[0] != "github_repo_info" {
		t.Fatalf("expected github_repo_info ONLY for explicit github URL, got %v", resGH.Sources)
	}
	if !strings.Contains(resGH.FormatContext(), "charmbracelet/bubbletea") {
		t.Fatalf("expected repo info in enriched context")
	}

	gh, err := c.ExecuteTool(context.Background(), "github_repos", map[string]any{"q": "bubbletea"})
	if err != nil {
		t.Fatalf("github_repos error: %v", err)
	}
	b, _ := json.Marshal(gh)
	if !strings.Contains(string(b), "charmbracelet/bubbletea") {
		t.Fatalf("unexpected github result: %s", string(b))
	}
}
