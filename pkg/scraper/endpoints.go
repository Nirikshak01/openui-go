package scraper

// EndpointSpec describes a built-in zero-API-key public endpoint or scraper tool.
type EndpointSpec struct {
	Name        string
	Category    string
	BaseURL     string
	Description string
	ArgsHint    string
}

// OpenEndpoints lists all built-in zero-key public APIs and scrapers supported by openui-go.
var OpenEndpoints = []EndpointSpec{
	{
		Name:        "github_repo_info",
		Category:    "dev",
		BaseURL:     "https://api.github.com/repos",
		Description: "Fetch detailed metadata (stars, forks, issues, license, language, topics, avatar, README excerpt) for a specific GitHub owner/repo.",
		ArgsHint:    `{ repo: string }`,
	},
	{
		Name:        "github_repos",
		Category:    "dev",
		BaseURL:     "https://api.github.com/search/repositories",
		Description: "Search trending/top GitHub repositories with stars, language, avatar URL, and repo link.",
		ArgsHint:    `{ q: string, sort?: "stars" | "updated", limit?: number }`,
	},
	{
		Name:        "hackernews",
		Category:    "news",
		BaseURL:     "https://hn.algolia.com/api/v1/search",
		Description: "Fetch Hacker News front-page or topic stories with points, comments, author, and URL.",
		ArgsHint:    `{ q?: string, limit?: number }`,
	},
	{
		Name:        "arxiv_papers",
		Category:    "research",
		BaseURL:     "https://export.arxiv.org/api/query",
		Description: "Search latest arXiv scientific papers with title, authors, abstract, published date, and PDF URL.",
		ArgsHint:    `{ q: string, limit?: number }`,
	},
	{
		Name:        "npm_package",
		Category:    "dev",
		BaseURL:     "https://registry.npmjs.org",
		Description: "Fetch npm package metadata (latest version, license, description, repo URL, maintainers).",
		ArgsHint:    `{ name: string }`,
	},
	{
		Name:        "pypi_package",
		Category:    "dev",
		BaseURL:     "https://pypi.org/pypi",
		Description: "Fetch PyPI Python package metadata (version, author, license, summary, project URL).",
		ArgsHint:    `{ name: string }`,
	},
	{
		Name:        "reddit_posts",
		Category:    "social",
		BaseURL:     "https://www.reddit.com",
		Description: "Fetch hot posts from a subreddit (scores, comments, thumbnail/preview, permalink).",
		ArgsHint:    `{ subreddit: string, limit?: number }`,
	},
	{
		Name:        "coingecko_markets",
		Category:    "crypto",
		BaseURL:     "https://api.coingecko.com/api/v3/coins/markets",
		Description: "Fetch live cryptocurrency market prices, 24h changes, market cap, and coin icons.",
		ArgsHint:    `{ limit?: number }`,
	},
	{
		Name:        "openmeteo_weather",
		Category:    "weather",
		BaseURL:     "https://api.open-meteo.com/v1/forecast",
		Description: "Fetch live weather and 7-day forecast for a city via Open-Meteo geocoding + forecast APIs.",
		ArgsHint:    `{ q: string }`,
	},
	{
		Name:        "wikipedia_search",
		Category:    "knowledge",
		BaseURL:     "https://en.wikipedia.org/api/rest_v1/page/summary",
		Description: "Search Wikipedia summaries with thumbnail images and article URLs.",
		ArgsHint:    `{ q: string, limit?: number }`,
	},
	{
		Name:        "openlibrary_books",
		Category:    "books",
		BaseURL:     "https://openlibrary.org/search.json",
		Description: "Search books with OpenLibrary cover URLs, authors, publish year, and ratings.",
		ArgsHint:    `{ q: string, limit?: number }`,
	},
	{
		Name:        "tvmaze_search",
		Category:    "tv",
		BaseURL:     "https://api.tvmaze.com/search/shows",
		Description: "Search TV series with posters, ratings, schedules, genres, and official URLs.",
		ArgsHint:    `{ q: string, limit?: number }`,
	},
	{
		Name:        "itunes_movies",
		Category:    "movies",
		BaseURL:     "https://itunes.apple.com/search",
		Description: "Search movies with high-res 600x600 poster artwork, genres, release year, and descriptions.",
		ArgsHint:    `{ q: string, limit?: number }`,
	},
	{
		Name:        "imdb_suggest",
		Category:    "movies",
		BaseURL:     "https://v3.sg.media-imdb.com/suggestion",
		Description: "Search IMDb titles/posters via public suggestion JSON.",
		ArgsHint:    `{ q: string, limit?: number }`,
	},
	{
		Name:        "jikan_top_anime",
		Category:    "anime",
		BaseURL:     "https://api.jikan.moe/v4/top/anime",
		Description: "Fetch top/airing/popular anime with MAL posters, scores, episodes, genres, synopsis, and URLs.",
		ArgsHint:    `{ filter?: "airing" | "upcoming" | "bypopularity" | "favorite", limit?: number }`,
	},
	{
		Name:        "jikan_search_anime",
		Category:    "anime",
		BaseURL:     "https://api.jikan.moe/v4/anime",
		Description: "Search anime titles on MyAnimeList via Jikan v4.",
		ArgsHint:    `{ q: string, limit?: number }`,
	},
	{
		Name:        "anilist_anime",
		Category:    "anime",
		BaseURL:     "https://graphql.anilist.co",
		Description: "Query AniList GraphQL for trending/popular anime with high-res cover art and ratings.",
		ArgsHint:    `{ q?: string, sort?: "TRENDING_DESC" | "POPULARITY_DESC" | "SCORE_DESC", limit?: number }`,
	},
	{
		Name:        "system_metrics",
		Category:    "system",
		BaseURL:     "local://proc",
		Description: "Read live local host OS, CPU load, RAM/Swap, and Storage mount metrics.",
		ArgsHint:    `{}`,
	},
	{
		Name:        "scrape_url",
		Category:    "web",
		BaseURL:     "https://",
		Description: "Scrape any public web page for title, OpenGraph image, description, links, and readable text.",
		ArgsHint:    `{ url: string }`,
	},
}
