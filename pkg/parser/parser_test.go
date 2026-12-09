package parser

import (
	"math/rand"
	"reflect"
	"testing"
)

func TestAutoCloseAndStreamingChunks(t *testing.T) {
	sp := NewStreamParser()

	// Partial chunk with unclosed string and brackets
	r1 := sp.Push("root = Card([hdr, tbl])\nhdr = CardHeader(\"Hello")
	if !r1.Incomplete {
		t.Fatalf("expected Incomplete=true for unclosed string")
	}
	if r1.Root == nil || r1.Root.Type != "Card" {
		t.Fatalf("expected Card root mid-stream, got %#v", r1.Root)
	}
	children, _ := r1.Root.Arg(0).([]any)
	if len(children) != 1 {
		t.Fatalf("expected 1 resolved child (hdr) while tbl is unresolved, got %d", len(children))
	}
	hdr := children[0].(*Node)
	if hdr.ArgString(0, "") != "Hello" {
		t.Fatalf("expected auto-closed string 'Hello', got %q", hdr.ArgString(0, ""))
	}

	// Second chunk completes header, adds reactive state & table
	sp.Push(" World\", \"Sub\")\n$q = \"alp\"\nitems = [{ name: \"alpha\", score: 10 }, { name: \"beta\", score: 20 }]\n")
	r2 := sp.Push("filtered = @Filter(items, \"name\", \"contains\", $q)\ntbl = Table([Col(\"Name\", filtered.name), Col(\"Badge\", @Each(filtered, \"x\", Badge(x.name, \"info\")))])")
	if r2.Incomplete {
		t.Fatalf("expected Incomplete=false after closing chunk")
	}
	children2, _ := r2.Root.Arg(0).([]any)
	if len(children2) != 2 {
		t.Fatalf("expected 2 children in Card, got %d", len(children2))
	}
	tbl := children2[1].(*Node)
	if tbl.Type != "Table" {
		t.Fatalf("expected Table node, got %s", tbl.Type)
	}
	cols := tbl.Arg(0).([]any)
	nameCol := cols[0].(*Node)
	colData := nameCol.Arg(1).([]any)
	if len(colData) != 1 || colData[0] != "alpha" {
		t.Fatalf("expected filtered column ['alpha'], got %#v", colData)
	}

	// Reactive state update preserves user value on Reparse
	sp.State["$q"] = ""
	r3 := sp.Reparse()
	tbl3 := r3.Root.Arg(0).([]any)[1].(*Node)
	colData3 := tbl3.Arg(0).([]any)[0].(*Node).Arg(1).([]any)
	if len(colData3) != 2 {
		t.Fatalf("expected 2 rows when $q cleared, got %d", len(colData3))
	}
}

func TestProtocolMarkersFencesAndActions(t *testing.T) {
	prog := "]]>openui:content?library=go%401.0.0\n```openui\nroot = Stack([t1, b1], \"row\")\nt1 = Text(\"Hi\")\nb1 = Button(\"Go\", Action([@Set($flag, true), @ToAssistant(\"Next\", { id: 42 })]))\n```\n]]>openui:end\n"
	res := Parse(prog, nil)
	if res.Root == nil || res.Root.Type != "Stack" {
		t.Fatalf("expected Stack root, got %#v", res.Root)
	}
	kids := res.Root.Arg(0).([]any)
	btn := kids[1].(*Node)
	act, ok := btn.Arg(1).(*Action)
	if !ok || len(act.Steps) != 2 {
		t.Fatalf("expected 2 action steps, got %#v", btn.Arg(1))
	}
	if act.Steps[0].Type != "Set" || act.Steps[0].Var != "$flag" || act.Steps[0].Value != true {
		t.Fatalf("unexpected Set step: %#v", act.Steps[0])
	}
	if act.Steps[1].Type != "ToAssistant" || act.Steps[1].Message != "Next" {
		t.Fatalf("unexpected ToAssistant step: %#v", act.Steps[1])
	}
}

func TestMultilineTernaryAndBuiltins(t *testing.T) {
	prog := `
$n = 3
nums = [10, 20, 30]
total = @Sum(nums)
avg = @Avg(nums)
root = Card([
  Text($n > 2
    ? "Total: " + total + " Avg: " + avg
    : "Low")
])
`
	res := Parse(prog, nil)
	if res.Root == nil || res.Root.Type != "Card" {
		t.Fatalf("expected Card root, got %#v", res.Root)
	}
	txt := res.Root.Arg(0).([]any)[0].(*Node).ArgString(0, "")
	if txt != "Total: 60 Avg: 20" {
		t.Fatalf("unexpected ternary/builtin evaluation: %q", txt)
	}
}

func TestMalformedPartialNeverPanics(t *testing.T) {
	partials := []string{
		"",
		"root =",
		"root = Card([",
		"root = Card([a])\na = Input(\"x\", \"unclosed\\",
		"??? === @@@",
		"$x = 1 + ",
	}
	for _, p := range partials {
		res := Parse(p, nil)
		_ = res.Incomplete
	}
}

func TestRandomChunkDifferentialStreaming(t *testing.T) {
	prog := `root = Card([hdr, filters, tabs, chart, actions])
hdr = CardHeader("Anime Radar — トップ", "Streaming UTF-8 ★ & reactive state")
$genre = "All"
$watchlist = 2
shows = [
  { title: "Solo Leveling ★", genre: "Action", score: 8.9, img: "https://example.com/solo.jpg" },
  { title: "Frieren: Beyond", genre: "Fantasy", score: 9.3, img: "https://example.com/frieren.jpg" },
  { title: "Dandadan ⚡", genre: "Action", score: 8.7, img: "https://example.com/dandadan.jpg" }
]
visible = $genre == "All" ? shows : @Filter(shows, "genre", "contains", $genre)
sorted = @Sort(visible, "score", "desc")
filters = Chips("genre", "single", [ChipItem("All", "All"), ChipItem("Action", "Action"), ChipItem("Fantasy", "Fantasy")], null, $genre)
tabs = Tabs([TabItem("posters", "Poster View", [cards]), TabItem("table", "Data View", [tbl])])
cards = Grid(@Each(sorted, "s", Card([
  Image(s.title, s.img),
  Text(s.title, "large-heavy"),
  Button("Watchlist +1", Action([@Increment($watchlist, 1), @OpenModal(s.title, s)]))
])), 3)
tbl = Table([Col("Title", sorted.title), Col("Score", sorted.score, "number")])
chart = BarChart(sorted.title, [Series("Rating", sorted.score)])
actions = Buttons([Button("Reset", @Reset($genre, $watchlist), "secondary")], "row")
`

	batch := Parse(prog, nil)
	if batch.Root == nil || batch.Incomplete {
		t.Fatalf("expected valid complete batch parse, incomplete=%v", batch.Incomplete)
	}

	rng := rand.New(rand.NewSource(1337))
	sp := NewStreamParser()
	for i := 0; i < len(prog); {
		step := 1 + rng.Intn(7)
		if i+step > len(prog) {
			step = len(prog) - i
		}
		res := sp.Push(prog[i : i+step])
		_ = res.Incomplete
		i += step
	}
	streamed := sp.Finish()

	if !reflect.DeepEqual(batch.Root, streamed.Root) {
		t.Fatalf("streamed AST differs from batch parse!\nbatch:    %#v\nstreamed: %#v", batch.Root, streamed.Root)
	}
	if !reflect.DeepEqual(batch.State, streamed.State) {
		t.Fatalf("streamed State differs from batch State: %#v vs %#v", streamed.State, batch.State)
	}

	// Byte-by-byte streaming must also resolve full $var defaults without truncation (e.g. "production")
	sp1 := NewStreamParser()
	prog1 := "$env = \"production\"\nroot = Text($env)\n"
	for i := 0; i < len(prog1); i++ {
		sp1.Push(prog1[i : i+1])
	}
	res1 := sp1.Finish()
	if res1.State["$env"] != "production" {
		t.Fatalf("expected full $env='production' after 1-byte streaming, got %#v", res1.State["$env"])
	}
}

func TestQuerySpecAndResultResolution(t *testing.T) {
	prog := `
$q = "go"
repos = Query("github_repos", { q: $q, limit: 5 }, { rows: [] })
root = Card([Text("Count: " + @Count(repos.rows))])
`
	sp := NewStreamParser()
	r1 := sp.Push(prog)
	r1 = sp.Finish()
	if len(r1.Queries) != 1 || r1.Queries[0].Tool != "github_repos" || len(r1.Queries[0].StateDeps) != 1 || r1.Queries[0].StateDeps[0] != "$q" {
		t.Fatalf("unexpected Queries metadata: %#v", r1.Queries)
	}
	if got := r1.Root.Arg(0).([]any)[0].(*Node).ArgString(0, ""); got != "Count: 0" {
		t.Fatalf("expected default Count: 0 before query resolves, got %q", got)
	}

	sp.QueryResults["repos"] = map[string]any{
		"rows": []any{map[string]any{"name": "bubbletea"}, map[string]any{"name": "lipgloss"}},
	}
	r2 := sp.Reparse()
	if got := r2.Root.Arg(0).([]any)[0].(*Node).ArgString(0, ""); got != "Count: 2" {
		t.Fatalf("expected Count: 2 after query resolves, got %q", got)
	}
}

func TestMergePatchIncrementalEditing(t *testing.T) {
	base := `root = Card([hdr, old])
hdr = CardHeader("Initial", "Sub")
old = Text("To remove")
$flag = true`
	patch := "```openui\nroot = Card([hdr, extra])\nhdr = CardHeader(\"Updated\", \"Live\")\nextra = Badge(\"NEW\", \"success\")\nold = null\n```"

	merged := MergePatch(base, patch)
	res := Parse(merged, nil)
	if res.Root == nil || res.Root.Type != "Card" {
		t.Fatalf("expected merged Card root, got %#v\nmerged:\n%s", res.Root, merged)
	}
	kids := res.Root.Arg(0).([]any)
	if len(kids) != 2 {
		t.Fatalf("expected 2 children in merged Card, got %d", len(kids))
	}
	if kids[0].(*Node).ArgString(0, "") != "Updated" || kids[1].(*Node).ArgString(0, "") != "NEW" {
		t.Fatalf("unexpected merged children: %#v", kids)
	}
}
