<div align="center">

<a href="https://www.openui.com" target="_blank" rel="noopener noreferrer">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./assets/openui-logo-dark.svg" />
    <source media="(prefers-color-scheme: light)" srcset="./assets/openui-logo-light.svg" />
    <img src="./assets/openui-logo-light.svg" alt="OpenUI" width="240" />
  </picture>
</a>

# openui-go

**Native Single-Binary Go Terminal UI Renderer for OpenUI Lang 1.0**

Built with Charm's [Bubble Tea](https://github.com/charmbracelet/bubbletea) & [Lip Gloss](https://github.com/charmbracelet/lipgloss) for **Burn The Chat (OpenUI Buildathon)** — **Renderer Track (Firestarter)**

[![Go 1.27+](https://img.shields.io/badge/Go-1.27%2B-00ADD8?style=flat-square&logo=go)](https://go.dev)
[![OpenUI Lang 1.0](https://img.shields.io/badge/OpenUI%20Lang-1.0%20Streaming-60a5fa?style=flat-square)](https://www.openui.com)
[![Kitty + TrueColor](https://img.shields.io/badge/Terminal%20Graphics-Kitty%20HD%20%2B%20TrueColor-a78bfa?style=flat-square)](#2-real-terminal-image-rendering-pkgmedia)
[![Zero-Key Scrapers](https://img.shields.io/badge/Open%20APIs-18%20Built--in%20Tools-4ade80?style=flat-square)](#3-universal-zero-key-open-apis--web-scraper-pkgscraper)
[![License: MIT](https://img.shields.io/badge/License-MIT-e4e4ea?style=flat-square)](./LICENSE)

<br />

<img src="./assets/preview.gif" alt="openui-go live streaming terminal UI preview" width="92%" />

<p><sub>4x speed preview — <a href="./assets/Preview.mp4">watch full 2m05s 720p demo video (assets/Preview.mp4)</a></sub></p>

</div>

---

## Why `openui-go`?

AI chats trap structured workflows inside walls of scrolling markdown. **`openui-go`** burns the chat inside a single native Go binary: stream **OpenUI Lang 1.0** over SSE from **OpenUI Gateway** (or pipe `git log`, `git diff`, or local files via `stdin`), enrich prompts in real time with **18 zero-API-key Open APIs & web scrapers**, and interact directly inside a responsive terminal interface with **Kitty HD graphics**, **24-bit TrueColor half-blocks**, **Unicode Braille charts**, **detail modals**, and **mouse click hitboxes**.

---

## Screenshots

<div align="center">
  <img src="./assets/1.png" alt="Live System, RAM, Storage & Diagnostics Dashboard" width="49%" />
  <img src="./assets/7.png" alt="GitHub Repository Summary Card with Kitty HD Avatar" width="49%" />
</div>
<br />
<div align="center">
  <img src="./assets/4.png" alt="Live CoinGecko Crypto Dashboard with HD Coin Logos" width="49%" />
  <img src="./assets/5.png" alt="Inspect Detail Modal with Open Page & Clipboard Actions" width="49%" />
</div>
<br />
<div align="center">
  <img src="./assets/2.png" alt="Anime Catalog with Live AniList Posters & Genre Chips" width="49%" />
  <img src="./assets/3.png" alt="Detail Modal with Full HD Poster & Canonical Links" width="49%" />
</div>
<br />
<div align="center">
  <img src="./assets/6.png" alt="Latest arXiv AI Papers with Field Filter Chips & PDF Links" width="88%" />
</div>

---

## Architecture

```text
  User Prompt / UNIX Pipe (stdin) / --file / URL
        │
        ▼
  pkg/scraper  ── 18 zero-key Open APIs + HTML/OpenGraph scraper
        │         (pre-enriches prompts & executes OpenUI Query() tools)
        ▼
  pkg/gateway  ── OpenUI Gateway SSE client (/v1/chat/completions)
        │
        ▼
  pkg/parser   ── Incremental streaming OpenUI Lang 1.0 parser
        │         (AutoClose, UTF-8 safety, $var state, MergePatch, Built-ins)
        ▼
  pkg/renderer + pkg/media + pkg/state
        │         (Lip Gloss layouts, Kitty U+10EEEE HD / TrueColor ▀,
        │          Braille charts, Modal drawer, ANSI-stripped mouse hitboxes)
        ▼
  cmd/openui-go ─ Bubble Tea Alt-Screen TUI (viewport, textinput, /dev/tty)
```

---

## Core Capabilities

### 1. Streaming OpenUI Lang 1.0 Parser (`pkg/parser`)
- Incrementally parses `name = expression` statements across arbitrary 1-byte and multi-byte UTF-8 chunk boundaries.
- Auto-closes unclosed strings and nested brackets mid-stream (`AutoClose`), supports multi-line ternaries, hoisted references, and OpenUI 1.0 Section 7 `MergePatch` incremental edits.
- Evaluates reactive `$var` state, built-ins (`@Count`, `@Sum`, `@Avg`, `@Min`, `@Max`, `@First`, `@Last`, `@Filter`, `@Sort`, `@Round`, `@Abs`, `@Floor`, `@Ceil`, `@Upper`, `@Lower`, `@Join`, `@Each`), and `Query(...)` / `Mutation(...)` lifecycles.

### 2. Real Terminal Image Rendering (`pkg/media`)
- **Kitty Graphics Protocol (`U=1` + `U+10EEEE` Unicode Placeholders):** Uploads PNG virtual placements once and renders official `U+10EEEE` + `rowcolumn-diacritics` grids inside Lip Gloss cards and `bubbles/viewport` — scrolling, tab-switching, and modal previews clip cleanly at native resolution on Kitty / Ghostty.
- **24-bit TrueColor Half-Block Fallback:** Pure-Go decoder (`PNG`, `JPEG`, `GIF`, `WebP` via `golang.org/x/image/webp`) with `draw.CatmullRom` scaling rendering 2 vertical pixels per cell (`▀`) for universal terminal support.
- **Non-Blocking Async Fetch:** 5s HTTP timeout, in-flight deduplication, thread-safe cache, and styled fallback banners.

### 3. Universal Zero-Key Open APIs & Web Scraper (`pkg/scraper`)
Works out of the box with zero API keys — both as automatic pre-prompt enrichment and via live OpenUI `Query(tool, args, defaults)`:
- **Developer & Code:** `github_repo_info` (repo stats + README), `github_repos`, `npm_package`, `pypi_package`, `hackernews`, `arxiv_papers`
- **System Telemetry (`pkg/sysinfo`):** `system_metrics` (live Linux `/proc/meminfo`, `/proc/loadavg`, `/proc/uptime`, `statfs` storage mounts)
- **Media & Discovery:** `itunes_movies`, `tvmaze_search`, `imdb_suggest`, `jikan_top_anime`, `jikan_search_anime`, `anilist_anime`
- **Knowledge, Markets & Web:** `wikipedia_search`, `openlibrary_books`, `coingecko_markets`, `openmeteo_weather`, `reddit_posts`, `scrape_url` (HTML + OpenGraph / Twitter metadata + links)

### 4. Interactive Components, Charts & Actions (`pkg/renderer`, `pkg/state`)
- **Layout:** `Stack` (auto-wrapping rows), `Card` (equal-height grid alignment), `CardHeader`, `InlineHeader`, `Grid`, `Columns`, `Row`, `Divider` / `Separator`, `Tabs` / `TabItem`, `Accordion` / `AccordionItem`, `Steps`, `Carousel`, `Modal`, `Form`, `FormControl`
- **Display & Charts:** `Image`, `ImageBlock`, `ImageGallery`, `VisualCardBlock`, `CompositeCardBlock`, `BarChart`, `HorizontalBarChart`, `LineChart` & `AreaChart` (Unicode Braille `⣿`), `Sparkline` (`▁▂▃▄▅▆▇█`), `PieChart`, `Text`, `Markdown` (with inline `**bold**` & `` `code` ``), `CodeBlock`, `Stat`, `Badge` / `Tag`, `Progress`, `Callout`, `ListBlock`, `EntityList`, `Table` + `Col`
- **Interactive Widgets:** `Button`, `IconButton`, `Chips` / `ChipItem`, `Input`, `TextArea`, `Checkbox` / `Toggle`, `CheckBoxGroup`, `SwitchGroup`, `RadioGroup`, `Slider`, `Select` / `SelectItem`, `FollowUpBlock`
- **Action Pipelines (`Action([...])`):** `@Set`, `@Toggle`, `@Increment`, `@AppendItem`, `@RemoveItem`, `@Reset`, `@Run`, `@OpenModal` / `@Inspect`, `@CopyToClipboard` (OSC 52 + `wl-copy`/`xclip`/`pbcopy`), `@OpenUrl`, `@ToAssistant`

---

## Quickstart

### Prerequisites
- **Go 1.24+** (tested with Go `1.27.4`)

```bash
git clone https://github.com/Nirikshak01/openui-go.git
cd openui-go
go build ./cmd/openui-go
```

### 1. Offline Live System, RAM, Storage & Diagnostics Demo (No API Key Required)
```bash
./openui-go -demo    # or ./openui-go demo
```

### 2. Live OpenUI Gateway Mode
Generate a free key with the OpenUI CLI or export `THESYS_API_KEY`:
```bash
npx @openuidev/cli@latest generate-api-key
export THESYS_API_KEY="sk-th-..."

# GitHub repository deep-dive card
./openui-go "build an interactive summary card for https://github.com/charmbracelet/bubbletea"

# Live CoinGecko crypto dashboard
./openui-go "live crypto market dashboard for top coins with logos, price bar chart, sortable table, and inspect modal"

# Latest arXiv AI papers
./openui-go "latest arXiv AI papers with authors, summary cards, inspect modal, and paper links"

# Media catalog with Kitty HD posters & reactive genre chips
./openui-go "top latest and popular anime this year with posters, ratings, genre chips, bar chart, and inspect modals"

# UNIX pipe / file context mode (interactive TUI stays attached via /dev/tty)
git log -n 10 --stat | ./openui-go "build an interactive commit & changelog dashboard"
./openui-go --file ./go.mod "Audit these Go dependencies"
```

### Flags
| Flag | Description |
| --- | --- |
| `--demo` / `-demo` | Launch offline live System, RAM, Storage & Diagnostics demo |
| `--model <id>` | OpenUI Gateway model ID (default `google/gemini-3.6-flash-free`) |
| `--file <path>` | Attach a local file as prompt context |
| `--no-scrape` | Disable automatic live Open-API / URL scraping enrichment |
| `--allow-exec` | Allow optional local utility actions |

---

## Controls

| Input | Action |
| --- | --- |
| `Tab` / `j` / `Down` | Focus next interactive widget |
| `Shift+Tab` / `k` / `Up` | Focus previous interactive widget |
| `h` / `l` / `Left` / `Right` | Spatial focus across columns (or step focused `Slider`) |
| `Enter` / Mouse Click | Activate focused widget (`Button`, `Chip`, `Input`, `Checkbox`, `Radio`, `Select`, `Tab`, `Accordion`) |
| `Space` | Quick toggle `Checkbox`, `Chip`, `Radio`, `Accordion`, `Select`, or `Tab` |
| `PgUp` / `PgDn` / Mouse Wheel | Scroll viewport |
| `/` | Open inline prompt bar (`/new <prompt>` starts a fresh session) |
| `Ctrl+N` | Reset conversation context and open fresh prompt bar |
| `Esc` | Close modal / cancel input / stop active stream |
| `r` | Toggle raw OpenUI Lang stream view |
| `?` | Toggle keyboard shortcut overlay |
| `q` / `Ctrl+C` | Quit (cleans up Kitty graphics placements) |

---

## Verification

```bash
go test -count=1 -race -v ./...
go vet ./...
go build ./cmd/openui-go
```
