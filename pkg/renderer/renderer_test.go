package renderer

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/openui-hackathon/openui-go/pkg/media"
	"github.com/openui-hackathon/openui-go/pkg/parser"
)

func TestRenderFullSpecCoverageAndHitboxes(t *testing.T) {
	cache := media.NewCache()
	cache.ForceHalfBlk = true
	cache.RegisterImage("mem://poster1.png", media.GenerateGradientPoster("Solo Leveling", 20, 28))

	prog := `
$genre = "Action"
$vol = 42
$plan = "pro"
$open = false
root = Card([hdr, grid, chips, prog, bar, line, spark, pie, acc, div1, md, code, lst, tbl, controls, tabs])
hdr = CardHeader("Title", "Subtitle")
grid = Grid([
  Card([Image("Poster", "mem://poster1.png"), Stat("Nodes", "4", "+1", "up"), Button("Inspect", @OpenModal("Node 1", { name: "Node 1" }))]),
  Card([Stat("Alerts", "0", "0%", "down"), Button("Inspect", @OpenModal("Node 2", { name: "Node 2" }))])
], 2)
chips = Chips("genre", "single", [ChipItem("All", "All"), ChipItem("Action", "Action")], null, $genre)
prog = Progress("Sync", 80, 100)
bar = BarChart(["Jan", "Feb"], [Series("Traffic", [40, 85])])
line = LineChart(["Q1", "Q2", "Q3"], [Series("Score", [10, 45, 90])])
spark = Sparkline([1, 4, 2, 8, 5], "Latency")
pie = PieChart(["OK", "Warn"], [85, 15])
acc = Accordion([AccordionItem("a1", "Details", [Text("Expanded body")])])
div1 = Divider("Details")
md = Markdown("# Heading\n- **Bold** item with ` + "`inline_code`" + `")
code = CodeBlock("go", "fmt.Println(\"ok\")")
lst = ListBlock([ListItem("First", "Sub", null, "Open", @ToAssistant("Open"))], "number")
tbl = Table([Col("Name", ["api", "worker"]), Col("Status", [Badge("ok", "success"), Badge("warn", "warning")])])
controls = Form("f", Buttons([Button("Save", @ToAssistant("Save"))], "row"), [
  FormControl("Email", Input("email", "a@b.com", "email", { required: true })),
  FormControl("Notes", TextArea("notes", "Write notes...")),
  FormControl("Level", Slider("vol", "continuous", 0, 100, 5, [42], "Volume", null, $vol)),
  FormControl("Plan", RadioGroup("plan", [RadioItem("Pro", "Fast", "pro"), RadioItem("Free", "Basic", "free")], null, $plan)),
  FormControl("Env", Select("env", [SelectItem("prod", "Prod")])),
  FormControl("Agree", Checkbox("agree", "Accept", true))
])
tabs = Tabs([TabItem("t1", "Tab 1", [Text("Inside")]), TabItem("t2", "Empty", [])])
`
	parsed := parser.Parse(prog, nil)
	out := Render(parsed, &RenderContext{Width: 96, State: parsed.State, ImageCache: cache})
	plain := ansi.Strip(out.View)

	for _, want := range []string{"Title", "Nodes", "Sync", "Details", "Heading", "Bold", "inline_code", "fmt.Println", "api", "worker", "Save", "Tab 1", "Traffic", "Latency", "Expanded body", "Pro"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("expected rendered output to contain %q", want)
		}
	}
	if strings.Contains(plain, "**Bold**") || strings.Contains(plain, "`inline_code`") {
		t.Fatalf("expected markdown bold/code markers to be rendered, not left raw in:\n%s", plain)
	}
	if !strings.Contains(out.View, "▀") {
		t.Fatalf("expected TrueColor half-block art for cached poster image")
	}
	if len(out.Focusables) < 10 {
		t.Fatalf("expected >= 10 focusable widgets, got %d", len(out.Focusables))
	}

	// Verify side-by-side duplicate "Inspect" buttons got distinct ColStart positions!
	var inspectCols []int
	for _, f := range out.Focusables {
		if f.ColEnd <= f.ColStart {
			t.Fatalf("invalid hitbox for %s (%s): %d..%d", f.ID, f.MatchText, f.ColStart, f.ColEnd)
		}
		if f.Kind == "button" && f.Label == "Inspect" {
			inspectCols = append(inspectCols, f.ColStart)
		}
	}
	if len(inspectCols) != 2 || inspectCols[0] == inspectCols[1] {
		t.Fatalf("expected 2 distinct side-by-side Inspect hitboxes, got %v", inspectCols)
	}
}

func TestValidateFieldRules(t *testing.T) {
	if msg := ValidateField("", map[string]any{"required": true}); msg == "" {
		t.Fatalf("expected required error")
	}
	if msg := ValidateField("https://example.com", map[string]any{"url": true}); msg != "" {
		t.Fatalf("expected valid URL, got %q", msg)
	}
	if msg := ValidateField("not-a-url", map[string]any{"url": true}); msg == "" {
		t.Fatalf("expected invalid URL error")
	}
	if msg := ValidateField("abc123", map[string]any{"pattern": "^[a-z]+[0-9]+$"}); msg != "" {
		t.Fatalf("expected pattern match, got %q", msg)
	}
	if msg := ValidateField("123abc", map[string]any{"pattern": "^[a-z]+[0-9]+$"}); msg == "" {
		t.Fatalf("expected pattern failure")
	}
}
