package scraper

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/openui-hackathon/openui-go/pkg/sysinfo"
)

const (
	defaultTimeout  = 5 * time.Second
	defaultCacheTTL = 5 * time.Minute
	maxBodyBytes    = 2 << 20 // 2 MiB
	scraperUA       = "openui-go/1.0 (+https://github.com/openui-hackathon/openui-go)"
)

type cacheItem struct {
	val       any
	expiresAt time.Time
}

// Client executes zero-key public API queries and HTML/OG page scraping with caching.
type Client struct {
	HTTPClient *http.Client
	CacheTTL   time.Duration

	// Configurable base URLs (overridable in tests)
	JikanBase       string
	AniListURL      string
	TVMazeBase      string
	ITunesSearchURL string
	IMDbSuggestBase string
	GitHubAPIBase   string
	GitHubSearchURL string
	HackerNewsURL   string
	ArxivURL        string
	NpmRegistryURL  string
	PyPIBaseURL     string
	RedditBaseURL   string
	WikipediaBase   string
	OpenLibraryURL  string
	CoinGeckoURL    string
	OpenMeteoGeoURL string
	OpenMeteoURL    string

	mu    sync.RWMutex
	cache map[string]cacheItem
}

// DefaultClient is the shared scraper/Open-API client.
var DefaultClient = NewClient()

// NewClient initializes a scraper client with production public endpoints.
func NewClient() *Client {
	return &Client{
		HTTPClient:      &http.Client{Timeout: defaultTimeout},
		CacheTTL:        defaultCacheTTL,
		JikanBase:       "https://api.jikan.moe/v4",
		AniListURL:      "https://graphql.anilist.co",
		TVMazeBase:      "https://api.tvmaze.com",
		ITunesSearchURL: "https://itunes.apple.com/search",
		IMDbSuggestBase: "https://v3.sg.media-imdb.com/suggestion",
		GitHubAPIBase:   "https://api.github.com",
		GitHubSearchURL: "https://api.github.com/search/repositories",
		HackerNewsURL:   "https://hn.algolia.com/api/v1/search",
		ArxivURL:        "https://export.arxiv.org/api/query",
		NpmRegistryURL:  "https://registry.npmjs.org",
		PyPIBaseURL:     "https://pypi.org/pypi",
		RedditBaseURL:   "https://www.reddit.com",
		WikipediaBase:   "https://en.wikipedia.org",
		OpenLibraryURL:  "https://openlibrary.org/search.json",
		CoinGeckoURL:    "https://api.coingecko.com/api/v3/coins/markets",
		OpenMeteoGeoURL: "https://geocoding-api.open-meteo.com/v1/search",
		OpenMeteoURL:    "https://api.open-meteo.com/v1/forecast",
		cache:           make(map[string]cacheItem),
	}
}

// EnrichResult holds live verified data fetched prior to sending a prompt to the LLM.
type EnrichResult struct {
	Sources []string
	Data    map[string]any
}

// FormatContext renders EnrichResult as a compact JSON prompt attachment.
func (e EnrichResult) FormatContext() string {
	if len(e.Data) == 0 {
		return ""
	}
	b, err := json.MarshalIndent(e.Data, "", "  ")
	if err != nil {
		return ""
	}
	s := string(b)
	if len(s) > 16000 {
		s = s[:16000] + "\n..."
	}
	return "Verified live scraped/API data (build ONLY what the user requested using these exact titles, image URLs, stats, summaries, and canonical URLs with Image(...) and @OpenUrl(...)):\n" + s
}

var reURL = regexp.MustCompile(`https?://[^\s"'<>)\]]+`)

// EnrichPrompt detects explicit URLs or domain intents in prompt and fetches real public data in parallel.
func (c *Client) EnrichPrompt(ctx context.Context, prompt string) EnrichResult {
	res := EnrichResult{Data: make(map[string]any)}
	lower := strings.ToLower(prompt)

	type job struct {
		key  string
		tool string
		args map[string]any
	}
	var jobs []job

	// 1. Explicit URLs take top priority: inspect exact target without polluting with unrelated searches.
	urls := reURL.FindAllString(prompt, 3)
	for idx, rawU := range urls {
		u := strings.TrimRight(rawU, ".,;:!?")
		if ownerRepo := extractGitHubOwnerRepo(u); ownerRepo != "" {
			jobs = append(jobs, job{
				key:  fmt.Sprintf("github_repo_%d", idx+1),
				tool: "github_repo_info",
				args: map[string]any{"repo": ownerRepo},
			})
			continue
		}
		if wikiTitle := extractWikipediaTitle(u); wikiTitle != "" {
			jobs = append(jobs, job{
				key:  fmt.Sprintf("wikipedia_%d", idx+1),
				tool: "wikipedia_search",
				args: map[string]any{"q": wikiTitle, "limit": 1},
			})
			continue
		}
		jobs = append(jobs, job{
			key:  fmt.Sprintf("scraped_page_%d", idx+1),
			tool: "scrape_url",
			args: map[string]any{"url": u},
		})
	}

	// 2. Domain intent detection only when no explicit URL was provided.
	if len(jobs) == 0 {
		cleanQuery := extractTopicQuery(prompt)
		switch {
		case containsAny(lower, "arxiv", "research paper", "papers on", "ml paper", "ai paper"):
			jobs = append(jobs, job{key: "papers", tool: "arxiv_papers", args: map[string]any{"q": cleanQuery, "limit": 6}})
		case containsAny(lower, "npm "):
			jobs = append(jobs, job{key: "npm", tool: "npm_package", args: map[string]any{"name": firstWord(cleanQuery)}})
		case containsAny(lower, "pypi", "pip package"):
			jobs = append(jobs, job{key: "pypi", tool: "pypi_package", args: map[string]any{"name": firstWord(cleanQuery)}})
		case containsAny(lower, "reddit", "r/"):
			sub := extractSubreddit(prompt)
			jobs = append(jobs, job{key: "reddit", tool: "reddit_posts", args: map[string]any{"subreddit": sub, "limit": 6}})
		case containsAny(lower, "system", "ram", "memory", "storage", "disk", "cpu", "diagnostics", "host"):
			jobs = append(jobs, job{key: "system", tool: "system_metrics", args: map[string]any{}})
		case containsAny(lower, "anime", "manga", "isekai", "shonen", "jikan", "anilist", "myanimelist", "crunchyroll"):
			if containsAny(lower, "top", "latest", "popular", "trending", "airing", "best", "this year") && len(cleanQuery) < 28 {
				jobs = append(jobs, job{key: "anime", tool: "jikan_top_anime", args: map[string]any{"filter": "bypopularity", "limit": 6}})
			} else {
				jobs = append(jobs, job{key: "anime", tool: "jikan_search_anime", args: map[string]any{"q": cleanQuery, "limit": 6}})
			}
		case containsAny(lower, "movie", "movies", "film", "films", "cinema", "tv show", "series", "netflix", "imdb"):
			jobs = append(jobs,
				job{key: "movies", tool: "itunes_movies", args: map[string]any{"q": cleanQuery, "limit": 6}},
				job{key: "tv_shows", tool: "tvmaze_search", args: map[string]any{"q": cleanQuery, "limit": 4}},
			)
		case containsAny(lower, "github", "repo", "repos", "repository", "open source"):
			jobs = append(jobs, job{key: "repos", tool: "github_repos", args: map[string]any{"q": cleanQuery, "sort": "stars", "limit": 6}})
		case containsAny(lower, "hacker news", "hackernews", "hn ", "tech news"):
			jobs = append(jobs, job{key: "stories", tool: "hackernews", args: map[string]any{"q": cleanQuery, "limit": 6}})
		case containsAny(lower, "crypto", "bitcoin", "ethereum", "solana", "market cap", "coin price"):
			jobs = append(jobs, job{key: "coins", tool: "coingecko_markets", args: map[string]any{"limit": 8}})
		case containsAny(lower, "weather", "forecast", "temperature"):
			city := extractCity(prompt)
			jobs = append(jobs, job{key: "weather", tool: "openmeteo_weather", args: map[string]any{"q": city}})
		case containsAny(lower, "book", "books", "novel", "author"):
			jobs = append(jobs, job{key: "books", tool: "openlibrary_books", args: map[string]any{"q": cleanQuery, "limit": 6}})
		case containsAny(lower, "wikipedia", "wiki", "who is", "what is"):
			jobs = append(jobs, job{key: "wiki", tool: "wikipedia_search", args: map[string]any{"q": cleanQuery, "limit": 4}})
		}
	}

	if len(jobs) == 0 {
		return res
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		go func(jb job) {
			defer wg.Done()
			val, err := c.ExecuteTool(ctx, jb.tool, jb.args)
			if err != nil || val == nil {
				return
			}
			mu.Lock()
			res.Sources = append(res.Sources, jb.tool)
			res.Data[jb.key] = val
			mu.Unlock()
		}(j)
	}
	wg.Wait()
	return res
}

// ExecuteTool runs any built-in Open API or scraper tool by exact name.
func (c *Client) ExecuteTool(ctx context.Context, name string, args map[string]any) (any, error) {
	if args == nil {
		args = map[string]any{}
	}
	cacheKey := name + "|" + fmt.Sprint(args)
	c.mu.RLock()
	if item, ok := c.cache[cacheKey]; ok && time.Now().Before(item.expiresAt) {
		c.mu.RUnlock()
		return item.val, nil
	}
	c.mu.RUnlock()

	var result any
	var err error

	switch name {
	case "github_repo_info":
		result, err = c.fetchGitHubRepoInfo(ctx, args)
	case "github_repos":
		result, err = c.fetchGitHubRepos(ctx, args)
	case "hackernews":
		result, err = c.fetchHackerNews(ctx, args)
	case "arxiv_papers":
		result, err = c.fetchArxiv(ctx, args)
	case "npm_package":
		result, err = c.fetchNPM(ctx, args)
	case "pypi_package":
		result, err = c.fetchPyPI(ctx, args)
	case "reddit_posts":
		result, err = c.fetchReddit(ctx, args)
	case "jikan_top_anime":
		result, err = c.fetchJikanTopAnime(ctx, args)
		if err != nil {
			result, err = c.fetchAniListAnime(ctx, map[string]any{"sort": "TRENDING_DESC", "limit": getIntArg(args, "limit", 6)})
		}
	case "jikan_search_anime":
		result, err = c.fetchJikanSearchAnime(ctx, args)
		if err != nil {
			result, err = c.fetchAniListAnime(ctx, args)
		}
	case "anilist_anime":
		result, err = c.fetchAniListAnime(ctx, args)
	case "tvmaze_search":
		result, err = c.fetchTVMaze(ctx, args)
	case "itunes_movies":
		result, err = c.fetchITunesMovies(ctx, args)
	case "imdb_suggest":
		result, err = c.fetchIMDbSuggest(ctx, args)
	case "wikipedia_search":
		result, err = c.fetchWikipedia(ctx, args)
	case "openlibrary_books":
		result, err = c.fetchOpenLibrary(ctx, args)
	case "coingecko_markets":
		result, err = c.fetchCoinGecko(ctx, args)
	case "openmeteo_weather":
		result, err = c.fetchOpenMeteo(ctx, args)
	case "system_metrics":
		return sysinfo.Collect(), nil
	case "scrape_url":
		result, err = c.scrapeURL(ctx, getStringArg(args, "url", ""))
	default:
		return nil, fmt.Errorf("unknown tool %q", name)
	}

	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	c.cache[cacheKey] = cacheItem{val: result, expiresAt: time.Now().Add(c.CacheTTL)}
	c.mu.Unlock()
	return result, nil
}

func (c *Client) getJSON(ctx context.Context, rawURL string, out any) error {
	reqCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", scraperUA)
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d from %s", resp.StatusCode, rawURL)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, maxBodyBytes)).Decode(out)
}

func (c *Client) fetchGitHubRepoInfo(ctx context.Context, args map[string]any) (any, error) {
	repo := strings.Trim(getStringArg(args, "repo", ""), "/")
	if repo == "" || !strings.Contains(repo, "/") {
		return nil, fmt.Errorf("expected owner/repo, got %q", repo)
	}
	u := fmt.Sprintf("%s/repos/%s", strings.TrimRight(c.GitHubAPIBase, "/"), repo)
	var raw struct {
		FullName    string   `json:"full_name"`
		Description string   `json:"description"`
		HTMLURL     string   `json:"html_url"`
		Homepage    string   `json:"homepage"`
		Language    string   `json:"language"`
		Stars       int      `json:"stargazers_count"`
		Forks       int      `json:"forks_count"`
		OpenIssues  int      `json:"open_issues_count"`
		Watchers    int      `json:"subscribers_count"`
		Topics      []string `json:"topics"`
		UpdatedAt   string   `json:"updated_at"`
		License     struct {
			SPDXID string `json:"spdx_id"`
			Name   string `json:"name"`
		} `json:"license"`
		Owner struct {
			Login     string `json:"login"`
			AvatarURL string `json:"avatar_url"`
		} `json:"owner"`
	}
	if err := c.getJSON(ctx, u, &raw); err != nil {
		return nil, err
	}
	readmeText := ""
	var readmeResp struct {
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
	}
	if err := c.getJSON(ctx, u+"/readme", &readmeResp); err == nil && readmeResp.Encoding == "base64" {
		cleaned := strings.ReplaceAll(readmeResp.Content, "\n", "")
		if dec, err := base64.StdEncoding.DecodeString(cleaned); err == nil {
			readmeText = truncateText(string(dec), 600)
		}
	}
	return map[string]any{
		"name":        raw.FullName,
		"description": raw.Description,
		"url":         raw.HTMLURL,
		"homepage":    raw.Homepage,
		"language":    firstNonEmpty(raw.Language, "Unknown"),
		"stars":       raw.Stars,
		"forks":       raw.Forks,
		"openIssues":  raw.OpenIssues,
		"watchers":    raw.Watchers,
		"license":     firstNonEmpty(raw.License.SPDXID, raw.License.Name, "Unspecified"),
		"topics":      raw.Topics,
		"avatar":      raw.Owner.AvatarURL,
		"updatedAt":   raw.UpdatedAt,
		"readme":      readmeText,
		"source":      "github_repo_info",
	}, nil
}

func (c *Client) fetchGitHubRepos(ctx context.Context, args map[string]any) (any, error) {
	q := getStringArg(args, "q", "stars:>5000")
	sortBy := getStringArg(args, "sort", "stars")
	limit := clampInt(getIntArg(args, "limit", 6), 1, 12)
	u := fmt.Sprintf("%s?q=%s&sort=%s&order=desc&per_page=%d", c.GitHubSearchURL, url.QueryEscape(q), url.QueryEscape(sortBy), limit)
	var raw struct {
		Items []struct {
			FullName    string `json:"full_name"`
			HTMLURL     string `json:"html_url"`
			Description string `json:"description"`
			Language    string `json:"language"`
			Stars       int    `json:"stargazers_count"`
			Forks       int    `json:"forks_count"`
			Owner       struct {
				AvatarURL string `json:"avatar_url"`
			} `json:"owner"`
		} `json:"items"`
	}
	if err := c.getJSON(ctx, u, &raw); err != nil {
		return nil, err
	}
	rows := make([]any, 0, len(raw.Items))
	for _, r := range raw.Items {
		rows = append(rows, map[string]any{
			"name":     r.FullName,
			"url":      r.HTMLURL,
			"avatar":   r.Owner.AvatarURL,
			"language": firstNonEmpty(r.Language, "Unknown"),
			"stars":    r.Stars,
			"forks":    r.Forks,
			"summary":  truncateText(r.Description, 200),
		})
	}
	return map[string]any{"rows": rows, "source": "github"}, nil
}

func (c *Client) fetchArxiv(ctx context.Context, args map[string]any) (any, error) {
	q := strings.TrimSpace(getStringArg(args, "q", "cat:cs.AI"))
	limit := clampInt(getIntArg(args, "limit", 6), 1, 10)
	searchExpr := q
	if !strings.Contains(q, ":") {
		fields := strings.Fields(q)
		if len(fields) == 0 {
			searchExpr = "cat:cs.AI"
		} else {
			for i, f := range fields {
				fields[i] = "all:" + f
			}
			searchExpr = strings.Join(fields, " AND ")
		}
	}
	u := fmt.Sprintf("%s?search_query=%s&start=0&max_results=%d&sortBy=submittedDate&sortOrder=descending",
		c.ArxivURL, url.QueryEscape(searchExpr), limit)
	reqCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", scraperUA)
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("arXiv HTTP %d", resp.StatusCode)
	}
	var feed struct {
		Entries []struct {
			Title     string `xml:"title"`
			Summary   string `xml:"summary"`
			Published string `xml:"published"`
			ID        string `xml:"id"`
			Authors   []struct {
				Name string `xml:"name"`
			} `xml:"author"`
		} `xml:"entry"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, maxBodyBytes)).Decode(&feed); err != nil {
		return nil, err
	}
	rows := make([]any, 0, len(feed.Entries))
	for _, e := range feed.Entries {
		var authors []string
		for i, a := range e.Authors {
			if i >= 3 {
				break
			}
			authors = append(authors, a.Name)
		}
		rows = append(rows, map[string]any{
			"title":     cleanText(e.Title),
			"authors":   strings.Join(authors, ", "),
			"published": strings.Split(e.Published, "T")[0],
			"url":       strings.TrimSpace(e.ID),
			"summary":   truncateText(cleanText(e.Summary), 220),
		})
	}
	return map[string]any{"rows": rows, "source": "arxiv"}, nil
}

func (c *Client) fetchNPM(ctx context.Context, args map[string]any) (any, error) {
	name := getStringArg(args, "name", "react")
	u := fmt.Sprintf("%s/%s", strings.TrimRight(c.NpmRegistryURL, "/"), url.PathEscape(name))
	var raw struct {
		Name        string            `json:"name"`
		Description string            `json:"description"`
		License     string            `json:"license"`
		Homepage    string            `json:"homepage"`
		DistTags    map[string]string `json:"dist-tags"`
	}
	if err := c.getJSON(ctx, u, &raw); err != nil {
		return nil, err
	}
	return map[string]any{
		"name":        raw.Name,
		"version":     raw.DistTags["latest"],
		"license":     raw.License,
		"url":         firstNonEmpty(raw.Homepage, "https://www.npmjs.com/package/"+raw.Name),
		"description": raw.Description,
		"source":      "npm",
	}, nil
}

func (c *Client) fetchPyPI(ctx context.Context, args map[string]any) (any, error) {
	name := getStringArg(args, "name", "fastapi")
	u := fmt.Sprintf("%s/%s/json", strings.TrimRight(c.PyPIBaseURL, "/"), url.PathEscape(name))
	var raw struct {
		Info struct {
			Name       string `json:"name"`
			Version    string `json:"version"`
			Summary    string `json:"summary"`
			Author     string `json:"author"`
			License    string `json:"license"`
			ProjectURL string `json:"project_url"`
			HomePage   string `json:"home_page"`
		} `json:"info"`
	}
	if err := c.getJSON(ctx, u, &raw); err != nil {
		return nil, err
	}
	return map[string]any{
		"name":    raw.Info.Name,
		"version": raw.Info.Version,
		"author":  raw.Info.Author,
		"license": raw.Info.License,
		"url":     firstNonEmpty(raw.Info.HomePage, raw.Info.ProjectURL),
		"summary": raw.Info.Summary,
		"source":  "pypi",
	}, nil
}

func (c *Client) fetchReddit(ctx context.Context, args map[string]any) (any, error) {
	sub := strings.TrimPrefix(getStringArg(args, "subreddit", "golang"), "r/")
	limit := clampInt(getIntArg(args, "limit", 6), 1, 12)
	u := fmt.Sprintf("%s/r/%s/hot.json?limit=%d", strings.TrimRight(c.RedditBaseURL, "/"), url.PathEscape(sub), limit)
	var raw struct {
		Data struct {
			Children []struct {
				Data struct {
					Title       string `json:"title"`
					Author      string `json:"author"`
					Score       int    `json:"score"`
					NumComments int    `json:"num_comments"`
					Permalink   string `json:"permalink"`
					Thumbnail   string `json:"thumbnail"`
					Selftext    string `json:"selftext"`
				} `json:"data"`
			} `json:"children"`
		} `json:"data"`
	}
	if err := c.getJSON(ctx, u, &raw); err != nil {
		return nil, err
	}
	rows := make([]any, 0, len(raw.Data.Children))
	for _, ch := range raw.Data.Children {
		d := ch.Data
		img := ""
		if strings.HasPrefix(d.Thumbnail, "http://") || strings.HasPrefix(d.Thumbnail, "https://") {
			img = d.Thumbnail
		}
		rows = append(rows, map[string]any{
			"title":    d.Title,
			"author":   d.Author,
			"score":    d.Score,
			"comments": d.NumComments,
			"image":    img,
			"url":      "https://www.reddit.com" + d.Permalink,
			"summary":  truncateText(d.Selftext, 180),
		})
	}
	return map[string]any{"rows": rows, "source": "reddit"}, nil
}

func (c *Client) fetchJikanTopAnime(ctx context.Context, args map[string]any) (any, error) {
	filter := getStringArg(args, "filter", "bypopularity")
	limit := clampInt(getIntArg(args, "limit", 6), 1, 12)
	u := fmt.Sprintf("%s/top/anime?filter=%s&limit=%d", strings.TrimRight(c.JikanBase, "/"), url.QueryEscape(filter), limit)
	return c.parseJikanList(ctx, u)
}

func (c *Client) fetchJikanSearchAnime(ctx context.Context, args map[string]any) (any, error) {
	q := getStringArg(args, "q", "anime")
	limit := clampInt(getIntArg(args, "limit", 6), 1, 12)
	u := fmt.Sprintf("%s/anime?q=%s&order_by=score&sort=desc&limit=%d", strings.TrimRight(c.JikanBase, "/"), url.QueryEscape(q), limit)
	return c.parseJikanList(ctx, u)
}

func (c *Client) parseJikanList(ctx context.Context, u string) (any, error) {
	var raw struct {
		Data []struct {
			Title    string  `json:"title"`
			URL      string  `json:"url"`
			Score    float64 `json:"score"`
			Episodes int     `json:"episodes"`
			Year     int     `json:"year"`
			Status   string  `json:"status"`
			Synopsis string  `json:"synopsis"`
			Images   struct {
				JPG struct {
					ImageURL      string `json:"image_url"`
					LargeImageURL string `json:"large_image_url"`
				} `json:"jpg"`
			} `json:"images"`
			Genres []struct {
				Name string `json:"name"`
			} `json:"genres"`
		} `json:"data"`
	}
	if err := c.getJSON(ctx, u, &raw); err != nil {
		return nil, err
	}
	rows := make([]any, 0, len(raw.Data))
	for _, it := range raw.Data {
		poster := firstNonEmpty(it.Images.JPG.LargeImageURL, it.Images.JPG.ImageURL)
		genre := "Anime"
		if len(it.Genres) > 0 {
			genre = it.Genres[0].Name
		}
		rows = append(rows, map[string]any{
			"title":    it.Title,
			"poster":   poster,
			"score":    it.Score,
			"episodes": it.Episodes,
			"year":     it.Year,
			"genre":    genre,
			"status":   it.Status,
			"url":      it.URL,
			"summary":  truncateText(it.Synopsis, 220),
		})
	}
	return map[string]any{"rows": rows, "source": "jikan"}, nil
}

func (c *Client) fetchAniListAnime(ctx context.Context, args map[string]any) (any, error) {
	q := strings.TrimSpace(getStringArg(args, "q", ""))
	sortMode := getStringArg(args, "sort", "TRENDING_DESC")
	limit := clampInt(getIntArg(args, "limit", 6), 1, 12)

	gql := `query ($search: String, $perPage: Int, $sort: [MediaSort]) {
  Page(perPage: $perPage) {
    media(type: ANIME, search: $search, sort: $sort) {
      title { english romaji }
      averageScore
      episodes
      seasonYear
      genres
      description(asHtml: false)
      siteUrl
      coverImage { extraLarge large }
    }
  }
}`
	vars := map[string]any{"perPage": limit, "sort": []string{sortMode}}
	if q != "" {
		vars["search"] = q
	}
	body, _ := json.Marshal(map[string]any{"query": gql, "variables": vars})

	reqCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, c.AniListURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", scraperUA)
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("AniList HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		Data struct {
			Page struct {
				Media []struct {
					Title struct {
						English string `json:"english"`
						Romaji  string `json:"romaji"`
					} `json:"title"`
					AverageScore int      `json:"averageScore"`
					Episodes     int      `json:"episodes"`
					SeasonYear   int      `json:"seasonYear"`
					Genres       []string `json:"genres"`
					Description  string   `json:"description"`
					SiteURL      string   `json:"siteUrl"`
					CoverImage   struct {
						ExtraLarge string `json:"extraLarge"`
						Large      string `json:"large"`
					} `json:"coverImage"`
				} `json:"media"`
			} `json:"Page"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBodyBytes)).Decode(&parsed); err != nil {
		return nil, err
	}
	rows := make([]any, 0, len(parsed.Data.Page.Media))
	for _, m := range parsed.Data.Page.Media {
		title := firstNonEmpty(m.Title.English, m.Title.Romaji)
		genre := "Anime"
		if len(m.Genres) > 0 {
			genre = m.Genres[0]
		}
		rows = append(rows, map[string]any{
			"title":    title,
			"poster":   firstNonEmpty(m.CoverImage.ExtraLarge, m.CoverImage.Large),
			"score":    float64(m.AverageScore) / 10.0,
			"episodes": m.Episodes,
			"year":     m.SeasonYear,
			"genre":    genre,
			"url":      m.SiteURL,
			"summary":  truncateText(reStripTags.ReplaceAllString(m.Description, " "), 220),
		})
	}
	return map[string]any{"rows": rows, "source": "anilist"}, nil
}

func (c *Client) fetchTVMaze(ctx context.Context, args map[string]any) (any, error) {
	q := getStringArg(args, "q", "popular")
	limit := clampInt(getIntArg(args, "limit", 6), 1, 10)
	u := fmt.Sprintf("%s/search/shows?q=%s", strings.TrimRight(c.TVMazeBase, "/"), url.QueryEscape(q))
	var raw []struct {
		Show struct {
			Name    string   `json:"name"`
			URL     string   `json:"url"`
			Genres  []string `json:"genres"`
			Status  string   `json:"status"`
			Summary string   `json:"summary"`
			Rating  struct {
				Average float64 `json:"average"`
			} `json:"rating"`
			Image struct {
				Medium   string `json:"medium"`
				Original string `json:"original"`
			} `json:"image"`
		} `json:"show"`
	}
	if err := c.getJSON(ctx, u, &raw); err != nil {
		return nil, err
	}
	rows := make([]any, 0, minInt(limit, len(raw)))
	for i, item := range raw {
		if i >= limit {
			break
		}
		genre := "TV"
		if len(item.Show.Genres) > 0 {
			genre = item.Show.Genres[0]
		}
		rows = append(rows, map[string]any{
			"title":   item.Show.Name,
			"poster":  firstNonEmpty(item.Show.Image.Medium, item.Show.Image.Original),
			"score":   item.Show.Rating.Average,
			"genre":   genre,
			"status":  item.Show.Status,
			"url":     item.Show.URL,
			"summary": truncateText(cleanText(reStripTags.ReplaceAllString(item.Show.Summary, " ")), 220),
		})
	}
	return map[string]any{"rows": rows, "source": "tvmaze"}, nil
}

func (c *Client) fetchITunesMovies(ctx context.Context, args map[string]any) (any, error) {
	q := getStringArg(args, "q", "action")
	limit := clampInt(getIntArg(args, "limit", 6), 1, 12)
	u := fmt.Sprintf("%s?term=%s&media=movie&limit=%d", c.ITunesSearchURL, url.QueryEscape(q), limit)
	var raw struct {
		Results []struct {
			TrackName        string `json:"trackName"`
			ArtistName       string `json:"artistName"`
			PrimaryGenreName string `json:"primaryGenreName"`
			ReleaseDate      string `json:"releaseDate"`
			ArtworkUrl100    string `json:"artworkUrl100"`
			TrackViewUrl     string `json:"trackViewUrl"`
			LongDescription  string `json:"longDescription"`
		} `json:"results"`
	}
	if err := c.getJSON(ctx, u, &raw); err != nil {
		return nil, err
	}
	rows := make([]any, 0, len(raw.Results))
	for _, r := range raw.Results {
		hiRes := strings.Replace(r.ArtworkUrl100, "100x100bb", "600x600bb", 1)
		year := ""
		if len(r.ReleaseDate) >= 4 {
			year = r.ReleaseDate[:4]
		}
		rows = append(rows, map[string]any{
			"title":    r.TrackName,
			"director": r.ArtistName,
			"genre":    r.PrimaryGenreName,
			"year":     year,
			"poster":   hiRes,
			"url":      r.TrackViewUrl,
			"summary":  truncateText(r.LongDescription, 220),
		})
	}
	return map[string]any{"rows": rows, "source": "itunes"}, nil
}

func (c *Client) fetchIMDbSuggest(ctx context.Context, args map[string]any) (any, error) {
	q := strings.ToLower(strings.TrimSpace(getStringArg(args, "q", "inception")))
	if q == "" {
		q = "a"
	}
	limit := clampInt(getIntArg(args, "limit", 6), 1, 10)
	first := q[:1]
	u := fmt.Sprintf("%s/%s/%s.json", strings.TrimRight(c.IMDbSuggestBase, "/"), url.PathEscape(first), url.PathEscape(q))
	var raw struct {
		D []struct {
			ID string `json:"id"`
			L  string `json:"l"`
			Q  string `json:"q"`
			S  string `json:"s"`
			Y  int    `json:"y"`
			I  struct {
				ImageURL string `json:"imageUrl"`
			} `json:"i"`
		} `json:"d"`
	}
	if err := c.getJSON(ctx, u, &raw); err != nil {
		return nil, err
	}
	rows := make([]any, 0, minInt(limit, len(raw.D)))
	for i, item := range raw.D {
		if i >= limit {
			break
		}
		rows = append(rows, map[string]any{
			"title":   item.L,
			"kind":    item.Q,
			"cast":    item.S,
			"year":    item.Y,
			"poster":  item.I.ImageURL,
			"url":     "https://www.imdb.com/title/" + item.ID + "/",
			"summary": item.S,
		})
	}
	return map[string]any{"rows": rows, "source": "imdb"}, nil
}

func (c *Client) fetchHackerNews(ctx context.Context, args map[string]any) (any, error) {
	q := strings.TrimSpace(getStringArg(args, "q", ""))
	limit := clampInt(getIntArg(args, "limit", 6), 1, 12)
	u := fmt.Sprintf("%s?tags=front_page&hitsPerPage=%d", c.HackerNewsURL, limit)
	if q != "" && q != "hacker news" && q != "tech news" && q != "popular" {
		u = fmt.Sprintf("%s?query=%s&tags=story&hitsPerPage=%d", c.HackerNewsURL, url.QueryEscape(q), limit)
	}
	var raw struct {
		Hits []struct {
			ObjectID    string `json:"objectID"`
			Title       string `json:"title"`
			URL         string `json:"url"`
			Author      string `json:"author"`
			Points      int    `json:"points"`
			NumComments int    `json:"num_comments"`
		} `json:"hits"`
	}
	if err := c.getJSON(ctx, u, &raw); err != nil {
		return nil, err
	}
	rows := make([]any, 0, len(raw.Hits))
	for _, h := range raw.Hits {
		link := h.URL
		if link == "" {
			link = "https://news.ycombinator.com/item?id=" + h.ObjectID
		}
		rows = append(rows, map[string]any{
			"title":    h.Title,
			"url":      link,
			"author":   h.Author,
			"points":   h.Points,
			"comments": h.NumComments,
		})
	}
	return map[string]any{"rows": rows, "source": "hackernews"}, nil
}

func (c *Client) fetchWikipedia(ctx context.Context, args map[string]any) (any, error) {
	q := getStringArg(args, "q", "Go (programming language)")
	limit := clampInt(getIntArg(args, "limit", 4), 1, 8)
	searchURL := fmt.Sprintf("%s/w/api.php?action=query&list=search&srsearch=%s&srlimit=%d&format=json",
		strings.TrimRight(c.WikipediaBase, "/"), url.QueryEscape(q), limit)
	var searchRes struct {
		Query struct {
			Search []struct {
				Title string `json:"title"`
			} `json:"search"`
		} `json:"query"`
	}
	if err := c.getJSON(ctx, searchURL, &searchRes); err != nil {
		return nil, err
	}
	rows := make([]any, 0, len(searchRes.Query.Search))
	for _, s := range searchRes.Query.Search {
		sumURL := fmt.Sprintf("%s/api/rest_v1/page/summary/%s", strings.TrimRight(c.WikipediaBase, "/"), url.PathEscape(strings.ReplaceAll(s.Title, " ", "_")))
		var sum struct {
			Title       string `json:"title"`
			Extract     string `json:"extract"`
			Description string `json:"description"`
			Thumbnail   struct {
				Source string `json:"source"`
			} `json:"thumbnail"`
			ContentURLs struct {
				Desktop struct {
					Page string `json:"page"`
				} `json:"desktop"`
			} `json:"content_urls"`
		}
		if err := c.getJSON(ctx, sumURL, &sum); err != nil {
			continue
		}
		rows = append(rows, map[string]any{
			"title":   sum.Title,
			"image":   sum.Thumbnail.Source,
			"url":     sum.ContentURLs.Desktop.Page,
			"tagline": sum.Description,
			"summary": truncateText(sum.Extract, 220),
		})
	}
	return map[string]any{"rows": rows, "source": "wikipedia"}, nil
}

func (c *Client) fetchOpenLibrary(ctx context.Context, args map[string]any) (any, error) {
	q := getStringArg(args, "q", "system design")
	limit := clampInt(getIntArg(args, "limit", 6), 1, 10)
	u := fmt.Sprintf("%s?q=%s&limit=%d", c.OpenLibraryURL, url.QueryEscape(q), limit)
	var raw struct {
		Docs []struct {
			Title            string   `json:"title"`
			AuthorName       []string `json:"author_name"`
			FirstPublishYear int      `json:"first_publish_year"`
			CoverI           int      `json:"cover_i"`
			Key              string   `json:"key"`
		} `json:"docs"`
	}
	if err := c.getJSON(ctx, u, &raw); err != nil {
		return nil, err
	}
	rows := make([]any, 0, len(raw.Docs))
	for _, d := range raw.Docs {
		author := "Unknown"
		if len(d.AuthorName) > 0 {
			author = d.AuthorName[0]
		}
		cover := ""
		if d.CoverI > 0 {
			cover = fmt.Sprintf("https://covers.openlibrary.org/b/id/%d-L.jpg", d.CoverI)
		}
		rows = append(rows, map[string]any{
			"title":  d.Title,
			"author": author,
			"year":   d.FirstPublishYear,
			"poster": cover,
			"url":    "https://openlibrary.org" + d.Key,
		})
	}
	return map[string]any{"rows": rows, "source": "openlibrary"}, nil
}

func (c *Client) fetchCoinGecko(ctx context.Context, args map[string]any) (any, error) {
	limit := clampInt(getIntArg(args, "limit", 8), 1, 15)
	u := fmt.Sprintf("%s?vs_currency=usd&order=market_cap_desc&per_page=%d&page=1&sparkline=false", c.CoinGeckoURL, limit)
	var raw []struct {
		ID                string  `json:"id"`
		Symbol            string  `json:"symbol"`
		Name              string  `json:"name"`
		Image             string  `json:"image"`
		CurrentPrice      float64 `json:"current_price"`
		MarketCap         float64 `json:"market_cap"`
		PriceChangePct24h float64 `json:"price_change_percentage_24h"`
	}
	if err := c.getJSON(ctx, u, &raw); err != nil {
		return nil, err
	}
	rows := make([]any, 0, len(raw))
	for _, coin := range raw {
		rows = append(rows, map[string]any{
			"name":      coin.Name,
			"symbol":    strings.ToUpper(coin.Symbol),
			"image":     coin.Image,
			"price":     coin.CurrentPrice,
			"change24h": coin.PriceChangePct24h,
			"marketCap": coin.MarketCap,
			"url":       "https://www.coingecko.com/en/coins/" + coin.ID,
		})
	}
	return map[string]any{"rows": rows, "source": "coingecko"}, nil
}

func (c *Client) fetchOpenMeteo(ctx context.Context, args map[string]any) (any, error) {
	city := getStringArg(args, "q", "Tokyo")
	geoURL := fmt.Sprintf("%s?name=%s&count=1&language=en&format=json", c.OpenMeteoGeoURL, url.QueryEscape(city))
	var geo struct {
		Results []struct {
			Name      string  `json:"name"`
			Country   string  `json:"country"`
			Latitude  float64 `json:"latitude"`
			Longitude float64 `json:"longitude"`
		} `json:"results"`
	}
	if err := c.getJSON(ctx, geoURL, &geo); err != nil {
		return nil, err
	}
	if len(geo.Results) == 0 {
		return nil, fmt.Errorf("location %q not found", city)
	}
	loc := geo.Results[0]
	wxURL := fmt.Sprintf("%s?latitude=%g&longitude=%g&current=temperature_2m,wind_speed_10m,relative_humidity_2m&daily=temperature_2m_max,temperature_2m_min&timezone=auto",
		c.OpenMeteoURL, loc.Latitude, loc.Longitude)
	var wx map[string]any
	if err := c.getJSON(ctx, wxURL, &wx); err != nil {
		return nil, err
	}
	wx["city"] = loc.Name
	wx["country"] = loc.Country
	wx["source"] = "openmeteo"
	return wx, nil
}

func (c *Client) scrapeURL(ctx context.Context, targetURL string) (any, error) {
	if !(strings.HasPrefix(targetURL, "http://") || strings.HasPrefix(targetURL, "https://")) {
		return nil, fmt.Errorf("invalid URL %q", targetURL)
	}
	reqCtx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", scraperUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.9,*/*;q=0.8")
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return nil, err
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "application/json") {
		var js any
		if json.Unmarshal(body, &js) == nil {
			return js, nil
		}
	}
	return ExtractHTMLMetadata(string(body), targetURL), nil
}

func extractGitHubOwnerRepo(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || !strings.EqualFold(u.Hostname(), "github.com") {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
		return parts[0] + "/" + strings.TrimSuffix(parts[1], ".git")
	}
	return ""
}

func extractWikipediaTitle(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || !strings.Contains(strings.ToLower(u.Hostname()), "wikipedia.org") {
		return ""
	}
	if strings.HasPrefix(u.Path, "/wiki/") {
		return strings.ReplaceAll(strings.TrimPrefix(u.Path, "/wiki/"), "_", " ")
	}
	return ""
}

func extractSubreddit(prompt string) string {
	for _, w := range strings.Fields(prompt) {
		lw := strings.ToLower(strings.Trim(w, ",.?!"))
		if strings.HasPrefix(lw, "r/") && len(lw) > 2 {
			return strings.TrimPrefix(lw, "r/")
		}
	}
	return "golang"
}

func firstWord(s string) string {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return s
	}
	return fields[0]
}

func containsAny(s string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(s, n) {
			return true
		}
	}
	return false
}

func extractTopicQuery(prompt string) string {
	cleaned := reURL.ReplaceAllString(prompt, " ")
	stop := map[string]bool{
		"find": true, "show": true, "me": true, "top": true, "latest": true, "popular": true,
		"this": true, "year": true, "with": true, "posters": true, "poster": true, "images": true,
		"image": true, "and": true, "the": true, "for": true, "info": true, "ratings": true,
		"build": true, "create": true, "make": true, "dashboard": true, "list": true, "of": true,
		"summary": true, "card": true, "interactive": true, "summarize": true,
	}
	var kept []string
	for _, w := range strings.Fields(cleaned) {
		lw := strings.ToLower(strings.Trim(w, ",.?!:;\"'"))
		if lw == "" || stop[lw] {
			continue
		}
		kept = append(kept, w)
	}
	if len(kept) == 0 {
		return "popular"
	}
	return strings.Join(kept, " ")
}

func extractCity(prompt string) string {
	words := strings.Fields(prompt)
	for i, w := range words {
		lw := strings.ToLower(w)
		if (lw == "in" || lw == "for") && i+1 < len(words) {
			return strings.Trim(words[i+1], ",.?!")
		}
	}
	return "Tokyo"
}

func truncateText(s string, maxLen int) string {
	s = strings.TrimSpace(reMultiSpace.ReplaceAllString(s, " "))
	if len(s) <= maxLen {
		return s
	}
	return strings.TrimSpace(s[:maxLen-1]) + "…"
}

func getStringArg(args map[string]any, key, fallback string) string {
	if v, ok := args[key]; ok && v != nil {
		s := strings.TrimSpace(fmt.Sprint(v))
		if s != "" {
			return s
		}
	}
	return fallback
}

func getIntArg(args map[string]any, key string, fallback int) int {
	if v, ok := args[key]; ok && v != nil {
		switch x := v.(type) {
		case float64:
			return int(x)
		case int:
			return x
		}
	}
	return fallback
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
