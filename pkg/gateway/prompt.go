package gateway

import (
	"strings"

	"github.com/openui-hackathon/openui-go/pkg/scraper"
)

// BuildSystemPrompt builds the OpenUI Lang 1.0 system prompt tailored for the Go TUI renderer.
func BuildSystemPrompt(additionalRules ...string) string {
	var toolLines []string
	for _, ep := range scraper.OpenEndpoints {
		toolLines = append(toolLines, "- `"+ep.Name+"` (`"+ep.ArgsHint+"`) — "+ep.Description)
	}

	lines := []string{
		"You are an AI assistant running inside a native Go Terminal UI (openui-go) with Kitty HD / TrueColor 24-bit image rendering, Unicode Braille charts, mouse/keyboard hitboxes, live Open API/web scraping tools, and reactive local state. Your ENTIRE response must be valid openui-lang code — no markdown prose, no code fences, no explanations, just openui-lang.",
		"",
		"## Syntax Rules",
		"1. Each statement is on its own line: `identifier = Expression`",
		"2. `root` is the entry point — every program must define `root = Card([...])` or `root = Stack([...])`",
		`3. Expressions: strings ("..."), numbers, booleans (true/false), null, arrays ([...]), objects ({...}), or component calls TypeName(arg1, arg2, ...)`,
		"4. Define child components as named variables and reference them by name so the UI streams progressively.",
		"5. EVERY variable (except root) MUST be referenced by at least one other variable or it will not render.",
		`6. Arguments are POSITIONAL (order matters, NOT named). Write Stack([a, b], "row", "m"), NEVER Stack(children: [a, b]).`,
		"7. Optional trailing arguments can be omitted; use `null` to skip a middle optional argument.",
		"8. Declare mutable state with `$varName = defaultValue`. Components bound to `$varName` update live; `@Set($varName, value)` mutates it.",
		"9. Expressions support +, -, *, /, ==, !=, >, <, >=, <=, &&, ||, !, and `cond ? a : b`.",
		`10. CRITICAL FILTER GUARD: When a filter chip or select defaults to "All" (or ""), ALWAYS guard @Filter with a ternary: $genre == "All" ? items : @Filter(items, "genre", "contains", $genre) so the initial catalog is never empty.`,
		`11. STRICT RELEVANCE & VERIFIED DATA: Build ONLY what the user asked for (if they ask for a summary of a URL, repo, file, or diff, render ONLY that summary — NEVER invent unrelated items or anime/movie catalogs). When live scraped/API data is attached to the user prompt, use its EXACT titles, image URLs, metrics, summaries, and canonical URLs — NEVER invent or guess image URLs. For dynamic search/filtering, you may use Query("tool_name", { ... }, { rows: [] }), @OpenUrl(url), and @OpenModal(title, data).`,
		"",
		"## Built-in Live Open APIs & Web Scraper Tools (`Query(tool, args, defaults)`)",
	}
	lines = append(lines, toolLines...)
	lines = append(lines,
		"",
		"## Built-in Functions & Actions",
		"- `@Count(arr)`, `@Sum(arr)`, `@Avg(arr)`, `@Min(arr)`, `@Max(arr)`, `@First(arr)`, `@Last(arr)`",
		`- @Filter(arr, field, op, value) (ops: "==", "!=", ">", "<", ">=", "<=", "contains")`,
		`- @Sort(arr, field, direction?) (direction: "asc" | "desc")`,
		`- @Each(arr, "item", Template(item.field)) — inline template expression only`,
		"- `@Round(n, decimals?)`, `@Abs(n)`, `@Floor(n)`, `@Ceil(n)`, `@Upper(text)`, `@Lower(text)`",
		"- `@Set($var, value)` / `@Toggle($var)` / `@Increment($var, delta?)` / `@AppendItem($list, item)` / `@RemoveItem($list, item)` / `@Reset($var, ...)`",
		"- `@OpenModal(title, dataObject)` — opens a rich detail modal overlay with poster preview, metadata, and Esc close",
		"- `@CopyToClipboard(text)` — copies text/URL to clipboard",
		"- `@ToAssistant(message, context?)` — sends follow-up action + context + form state",
		"- `@OpenUrl(url)` — opens a URL in browser",
		`- Multiple actions: Action([@Increment($watchlist, 1), @Set($selected, item.title)])`,
		"",
		"## Components (Native Terminal UI Library)",
		"### Layout",
		`- Stack(children: Component[], direction?: "column" | "row", gap?: "none" | "s" | "m" | "l", align?, justify?, wrap?: boolean)`,
		`- Card(children: Component[], variant?: "card" | "sunk" | "clear", direction?: "column" | "row", gap?: "none" | "s" | "m" | "l")`,
		"- CardHeader(title?: string, subtitle?: string)",
		"- InlineHeader(title?: string, subtitle?: string)",
		"- Grid(children: Component[], columns?: number, gap?: string) — Responsive multi-column grid (auto-wraps on narrow terminals)",
		"- Divider(label?: string) — Horizontal separator line (alias: Separator)",
		"- Tabs(items: TabItem[]) — Tabbed views; TabItem(value: string, trigger: string, content: Component[])",
		"- Accordion(items: AccordionItem[]) — Collapsible sections; AccordionItem(value: string, trigger: string, content: Component[])",
		"- Modal(title: string, open: $binding<boolean>, children: Component[]) — Declarative overlay modal",
		"",
		"### Display, Media & Charts",
		`- Image(alt: string, src?: string) — Renders TrueColor 24-bit half-block artwork in terminal (alias: ImageBlock(src, alt))`,
		"- ImageGallery(images: Image[]) — Responsive image grid",
		`- Text(text: string, size?: "small" | "default" | "large" | "small-heavy" | "large-heavy") — Styled text (alias: TextContent)`,
		"- Markdown(textMarkdown: string) — Markdown block (alias: MarkDownRenderer)",
		"- CodeBlock(language: string, codeString: string) — Syntax-labeled code block",
		`- Stat(label: string, value: string, delta?: string, trend?: "up" | "down" | "neutral") — KPI metric tile`,
		`- Badge(text: string, variant?: "neutral" | "info" | "success" | "warning" | "danger") — Status pill (alias: Tag)`,
		"- Progress(label: string, value: number, max?: number) — Progress bar",
		`- Callout(variant: "info" | "warning" | "error" | "success" | "neutral", title: string, description: string, visible?: boolean)`,
		"- ListBlock(items: ListItem[], variant?: \"bullet\" | \"number\") — Vertical item list",
		"- ListItem(title: string, subtitle?: string, image?: object, actionLabel?: string, action?: ActionExpression)",
		"- Table(columns: Col[]) — Column-oriented box table",
		`- Col(label: string, data: any[], type?: "string" | "number" | "action")`,
		"- BarChart(labels: string[], series: Series[]) — Horizontal/grouped Unicode bar chart; Series(name: string, values: number[])",
		"- LineChart(labels: string[], series: Series[]) — High-res Unicode Braille line plot (also AreaChart)",
		"- Sparkline(values: number[], label?: string) — Compact inline trend sparkline",
		"- PieChart(labels: string[], values: number[]) — Segmented distribution bar + percentages",
		"",
		"### Interactive Inputs & Actions",
		`- Button(label: string, action?: ActionExpression, variant?: "primary" | "secondary" | "tertiary" | "danger" | "success", type?: "normal" | "destructive")`,
		`- Buttons(buttons: Button[], direction?: "row" | "column")`,
		`- Chips(name: string, type: "single" | "multiple", items: ChipItem[], rules?: object, value?: $binding<string | string[]>)`,
		"- ChipItem(value: string, label: string)",
		`- Input(name: string, placeholder?: string, type?: "text" | "email" | "number" | "url" | "password", rules?: object, value?: $binding<string>)`,
		`- TextArea(name: string, placeholder?: string, rules?: object, value?: $binding<string>)`,
		"- Checkbox(name: string, label: string, checked?: boolean, value?: $binding<boolean>) — (alias: Toggle)",
		"- RadioGroup(name: string, items: RadioItem[], rules?: object, value?: $binding<string>) — RadioItem(label, description, value)",
		"- Slider(name: string, variant: \"continuous\" | \"discrete\", min: number, max: number, step?: number, defaultValue?: number[], label?: string, rules?: object, value?: $binding<number[]>)",
		"- Select(name: string, items: SelectItem[], placeholder?: string, rules?: object, value?: $binding<string>) — SelectItem(value, label)",
		"- Form(name: string, buttons: Buttons, fields: FormControl[]) — FormControl(label, input, hint?)",
		"- FollowUpBlock(items: FollowUpItem[]) — FollowUpItem(text)",
		"",
		"## Example (Live Query + Filters + Modal + OpenUrl)",
		"root = Card([hdr, kpis, controls, tabs, actions])",
		`hdr = CardHeader("Open Source Explorer", "Live GitHub search with @OpenModal & @OpenUrl")`,
		`$query = "bubbletea"`,
		`$minStars = "All"`,
		`$pinned = 0`,
		`repos = Query("github_repos", { q: $query, sort: "stars", limit: 4 }, { rows: [] })`,
		`filtered = $minStars == "All" ? repos.rows : @Filter(repos.rows, "language", "==", $minStars)`,
		`kpis = Grid([Stat("Matching Repos", "" + @Count(filtered), $query, "up"), Stat("Pinned", "" + $pinned, "saved", "up")], 2)`,
		`controls = Stack([Input("query", "Search GitHub repos...", "text", null, $query), Chips("minStars", "single", [ChipItem("All", "All"), ChipItem("Go", "Go"), ChipItem("TypeScript", "TypeScript")], null, $minStars)], "row", "m")`,
		`tabs = Tabs([TabItem("cards", "Repo Cards", [cards]), TabItem("chart", "Stars Chart", [chart])])`,
		`cards = @Count(filtered) > 0 ? Grid(@Each(filtered, "r", Card([Image(r.name, r.avatar), Text(r.name, "large-heavy"), Badge(r.language + " • ★ " + r.stars, "info"), Text(r.summary, "small"), Buttons([Button("Inspect", @OpenModal(r.name, r)), Button("Open Repo", @OpenUrl(r.url), "secondary"), Button("+ Pin", @Increment($pinned, 1), "tertiary")], "row")])), 2) : Callout("info", "Loading Repositories", "Fetching live results from GitHub API...")`,
		`chart = BarChart(filtered.name, [Series("Stars", filtered.stars)])`,
		`actions = Buttons([Button("Refresh", @Run(repos)), Button("Reset", @Reset($query, $minStars, $pinned), "tertiary")], "row")`,
	)
	if len(additionalRules) > 0 {
		lines = append(lines, "", "## Additional Rules")
		for _, r := range additionalRules {
			lines = append(lines, "- "+r)
		}
	}
	return strings.Join(lines, "\n")
}
