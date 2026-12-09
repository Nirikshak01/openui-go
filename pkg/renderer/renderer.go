package renderer

import (
	"fmt"
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
	"github.com/openui-hackathon/openui-go/pkg/media"
	"github.com/openui-hackathon/openui-go/pkg/parser"
	"github.com/openui-hackathon/openui-go/pkg/state"
)

// SelectOption represents an option inside a Select component.
type SelectOption struct {
	Value string
	Label string
}

// FieldEntry is an alias to state.FieldEntry for seamless form/page state sharing.
type FieldEntry = state.FieldEntry

// PendingImageFetch describes an uncached image URL queued during a render pass.
type PendingImageFetch struct {
	URL     string
	Cols    int
	MaxRows int
}

// Focusable describes an interactive widget and its mouse/keyboard metadata.
type Focusable struct {
	ID         string
	Kind       string // "button", "input", "textarea", "checkbox", "checkbox_group_item", "radio_item", "chip", "slider", "select", "tab", "accordion"
	Name       string
	Label      string
	MatchText  string // plain-text token used to locate hitbox coordinates
	Action     *parser.Action
	Variant    string
	Disabled   bool
	FormName   string
	BindingVar string
	ItemName   string
	ChipType   string // "single" | "multiple"
	Rules      map[string]any
	Options    []SelectOption
	Value      any
	Checked    bool
	StateKey   string
	TabValue   string
	SliderMin  float64
	SliderMax  float64
	SliderStep float64

	// Hitbox in rendered content coordinates (0-based lines, 0-based cell X range)
	Line      int
	LineStart int
	LineEnd   int
	ColStart  int
	ColEnd    int
}

// RenderContext carries state across a render pass.
type RenderContext struct {
	Width            int
	FocusedID        string
	FocusIndex       int
	ActiveID         string
	State            map[string]any
	FormState        map[string]map[string]FieldEntry
	PageFields       map[string]FieldEntry
	ValidationErrors map[string]string
	ImageCache       *media.Cache

	seq              int
	currentForm      string
	focusables       []Focusable
	pendingImages    []PendingImageFetch
	seenPendingURL   map[string]bool
	declarativeModal *state.ModalState
}

// RenderOutput contains the styled string, focusables, pending images, and active declarative modal.
type RenderOutput struct {
	View             string
	Focusables       []Focusable
	PendingImages    []PendingImageFetch
	DeclarativeModal *state.ModalState
	Context          *RenderContext
}

func (c *RenderContext) nextID(prefix string) string {
	c.seq++
	return fmt.Sprintf("%s_%d", prefix, c.seq)
}

func (c *RenderContext) isFocused(id string) bool {
	if c.FocusedID != "" {
		return c.FocusedID == id
	}
	return len(c.focusables) == c.FocusIndex
}

func (c *RenderContext) isActive(id string) bool {
	return c.ActiveID != "" && c.ActiveID == id
}

func (c *RenderContext) queueImage(url string, cols, maxRows int) {
	if url == "" {
		return
	}
	if c.seenPendingURL == nil {
		c.seenPendingURL = make(map[string]bool)
	}
	if c.seenPendingURL[url] {
		return
	}
	c.seenPendingURL[url] = true
	c.pendingImages = append(c.pendingImages, PendingImageFetch{
		URL:     url,
		Cols:    cols,
		MaxRows: maxRows,
	})
}

func (c *RenderContext) getFieldValue(name, bindingVar string, fallback any) any {
	if bindingVar != "" {
		if v, ok := c.State[bindingVar]; ok {
			return v
		}
	}
	if c.currentForm != "" {
		if fm, ok := c.FormState[c.currentForm]; ok {
			if fe, ok := fm[name]; ok {
				return fe.Value
			}
		}
	}
	if fe, ok := c.PageFields[name]; ok {
		return fe.Value
	}
	return fallback
}

func (c *RenderContext) registerField(name, compType string, val any, rules map[string]any, bindingVar string) {
	fe := FieldEntry{
		Name:          name,
		Value:         val,
		ComponentType: compType,
		Rules:         rules,
		BindingVar:    bindingVar,
	}
	if c.currentForm != "" {
		if c.FormState[c.currentForm] == nil {
			c.FormState[c.currentForm] = make(map[string]FieldEntry)
		}
		c.FormState[c.currentForm][name] = fe
	} else {
		c.PageFields[name] = fe
	}
}

// Render renders a parsed OpenUI Lang program tree with Lip Gloss.
func Render(res parser.ParseResult, ctx *RenderContext) RenderOutput {
	if ctx == nil {
		ctx = &RenderContext{Width: 84}
	}
	if ctx.Width < 36 {
		ctx.Width = 36
	}
	if ctx.State == nil {
		ctx.State = res.State
	}
	if ctx.FormState == nil {
		ctx.FormState = make(map[string]map[string]FieldEntry)
	}
	if ctx.PageFields == nil {
		ctx.PageFields = make(map[string]FieldEntry)
	}
	if ctx.ValidationErrors == nil {
		ctx.ValidationErrors = make(map[string]string)
	}
	if ctx.ImageCache == nil {
		ctx.ImageCache = media.DefaultCache
	}
	ctx.seq = 0
	ctx.focusables = nil
	ctx.pendingImages = nil
	ctx.seenPendingURL = make(map[string]bool)
	ctx.declarativeModal = nil

	if res.Root == nil {
		view := StyleMuted.Render("⏳ Waiting for OpenUI Lang stream...")
		return RenderOutput{View: view, Focusables: nil, Context: ctx}
	}

	view := renderNode(res.Root, ctx, ctx.Width)
	if strings.TrimSpace(ansi.Strip(view)) == "" {
		view = StyleMuted.Render("⏳ Building layout...")
	}
	locateHitboxes(view, ctx.focusables)
	return RenderOutput{
		View:             view,
		Focusables:       ctx.focusables,
		PendingImages:    ctx.pendingImages,
		DeclarativeModal: ctx.declarativeModal,
		Context:          ctx,
	}
}

type textSpan struct {
	start int
	end   int
}

func locateHitboxes(view string, focusables []Focusable) {
	if len(focusables) == 0 {
		return
	}
	rawLines := strings.Split(view, "\n")
	plainLines := make([]string, len(rawLines))
	for i, l := range rawLines {
		plainLines[i] = ansi.Strip(l)
	}

	claimed := make(map[int][]textSpan)
	isClaimed := func(ln, s, e int) bool {
		for _, sp := range claimed[ln] {
			if s < sp.end && e > sp.start {
				return true
			}
		}
		return false
	}

	findUnclaimed := func(startLine int, needle string) (int, int, bool) {
		for ln := startLine; ln < len(plainLines); ln++ {
			line := plainLines[ln]
			offset := 0
			for offset <= len(line) {
				idx := strings.Index(line[offset:], needle)
				if idx < 0 {
					break
				}
				bs := offset + idx
				be := bs + len(needle)
				if !isClaimed(ln, bs, be) {
					return ln, bs, true
				}
				offset = be
			}
		}
		return 0, 0, false
	}

	curLine := 0
	for i := range focusables {
		needle := focusables[i].MatchText
		if needle == "" {
			continue
		}
		ln, bs, ok := findUnclaimed(curLine, needle)
		if !ok && curLine > 0 {
			// Side-by-side Grid/Row columns can place later focusables on earlier lines.
			ln, bs, ok = findUnclaimed(0, needle)
		}
		if ok {
			claimed[ln] = append(claimed[ln], textSpan{start: bs, end: bs + len(needle)})
			colStart := runewidth.StringWidth(plainLines[ln][:bs])
			colWidth := runewidth.StringWidth(needle)
			focusables[i].Line = ln
			focusables[i].LineStart = ln
			focusables[i].LineEnd = ln
			focusables[i].ColStart = colStart
			focusables[i].ColEnd = colStart + colWidth

			// Expand vertical hitbox by 1 line when surrounded by top/bottom box borders.
			if ln > 0 && ln+1 < len(plainLines) {
				above := plainLines[ln-1]
				below := plainLines[ln+1]
				if (strings.Contains(above, "╭") || strings.Contains(above, "┌")) &&
					(strings.Contains(below, "╰") || strings.Contains(below, "└")) {
					focusables[i].LineStart = ln - 1
					focusables[i].LineEnd = ln + 1
				}
			}
			curLine = ln
		}
	}
}

func renderNode(node *parser.Node, ctx *RenderContext, width int) string {
	if node == nil {
		return ""
	}
	switch node.Type {
	case "Stack":
		children, _ := node.Arg(0).([]any)
		dir := node.ArgString(1, "column")
		gap := node.ArgString(2, "m")
		wrap, _ := node.Arg(5).(bool)
		return renderStackChildren(children, ctx, width, dir, gap, wrap)

	case "Row":
		children, _ := node.Arg(0).([]any)
		return renderStackChildren(children, ctx, width, "row", "m", true)

	case "Columns":
		children, _ := node.Arg(0).([]any)
		cols := 2
		if n, ok := node.Arg(1).(float64); ok && n >= 1 {
			cols = int(n)
		} else if len(children) > 0 && len(children) <= 4 {
			cols = len(children)
		}
		return renderGridNodes(children, ctx, width, cols, 2)

	case "Card":
		var children []any
		variant := "card"
		dir := "column"
		gap := "m"
		wrap := false
		// Support both Card(children, variant?, dir?, gap?) and Card(title, children)
		if titleStr, ok := node.Arg(0).(string); ok {
			kids, _ := node.Arg(1).([]any)
			children = append([]any{&parser.Node{Type: "CardHeader", Args: []any{titleStr}}}, kids...)
		} else {
			children, _ = node.Arg(0).([]any)
			variant = node.ArgString(1, "card")
			dir = node.ArgString(2, "column")
			gap = node.ArgString(3, "m")
			wrap, _ = node.Arg(6).(bool)
		}
		innerW := maxInt(16, width-6)
		if variant == "clear" {
			innerW = width
		}
		inner := renderStackChildren(children, ctx, innerW, dir, gap, wrap)
		if strings.TrimSpace(ansi.Strip(inner)) == "" {
			if variant == "clear" {
				return ""
			}
			inner = StyleMuted.Render("· empty")
		}
		switch variant {
		case "clear":
			return inner
		case "sunk":
			return StyleCardSunk.Width(maxInt(20, width-2)).Render(inner)
		default:
			if width < 48 {
				return StyleCardCompact.Width(maxInt(18, width-2)).Render(inner)
			}
			return StyleCard.Width(maxInt(24, width-2)).Render(inner)
		}

	case "CardHeader", "InlineHeader":
		title := node.ArgString(0, "")
		subtitle := node.ArgString(1, "")
		var parts []string
		if title != "" {
			parts = append(parts, StyleHeader.Width(width).Render(title))
		}
		if subtitle != "" {
			parts = append(parts, StyleSubtitle.Width(width).Render(subtitle))
		}
		return strings.Join(parts, "\n")

	case "Grid":
		children, _ := node.Arg(0).([]any)
		cols := 2
		if n, ok := node.Arg(1).(float64); ok && n >= 1 {
			cols = int(n)
		}
		return renderGridNodes(children, ctx, width, cols, 2)

	case "Divider", "Separator":
		label := node.ArgString(0, "")
		if label == "horizontal" || label == "vertical" {
			label = ""
		}
		if label != "" {
			tag := " " + label + " "
			tw := runewidth.StringWidth(tag)
			side := maxInt(2, (width-tw)/2)
			right := maxInt(2, width-side-tw)
			return StyleDivider.Render(strings.Repeat("─", side) + tag + strings.Repeat("─", right))
		}
		return StyleDivider.Render(strings.Repeat("─", maxInt(4, width)))

	case "Section", "SectionBlock":
		title := node.ArgString(0, "")
		var children []any
		if arr, ok := node.Arg(0).([]any); ok {
			children = arr
			title = ""
		} else {
			children, _ = node.Arg(1).([]any)
		}
		var parts []string
		if title != "" {
			parts = append(parts, StyleHeader.Width(width).Render(title))
		}
		body := renderStackChildren(children, ctx, width, "column", "m", false)
		if body != "" {
			parts = append(parts, body)
		}
		if len(parts) == 0 {
			return ""
		}
		return strings.Join(parts, "\n")

	case "SectionItem":
		title := node.ArgString(0, "")
		content, _ := node.Arg(1).([]any)
		var parts []string
		if title != "" {
			parts = append(parts, StyleHeader.Render(title))
		}
		if body := renderStackChildren(content, ctx, width, "column", "s", false); body != "" {
			parts = append(parts, body)
		}
		return strings.Join(parts, "\n")

	case "Tabs":
		items, _ := node.Arg(0).([]any)
		tabID := ctx.nextID("tabs")
		stateKey := "__tab_" + tabID
		type tabDef struct {
			val     string
			trigger string
			content []any
		}
		var defs []tabDef
		for _, it := range items {
			if tn, ok := it.(*parser.Node); ok && tn.Type == "TabItem" {
				val := tn.ArgString(0, fmt.Sprintf("%d", len(defs)+1))
				trig := tn.ArgString(1, "Tab")
				cont, _ := tn.Arg(2).([]any)
				defs = append(defs, tabDef{val: val, trigger: trig, content: cont})
			}
		}
		if len(defs) == 0 {
			return ""
		}
		active := anyToString(ctx.State[stateKey])
		if active == "" {
			active = defs[0].val
		}
		var pills []string
		activeContent := defs[0].content
		foundActive := false
		for _, td := range defs {
			isAct := td.val == active
			if isAct {
				activeContent = td.content
				foundActive = true
			}
			fid := fmt.Sprintf("%s_%s", tabID, td.val)
			focused := ctx.isFocused(fid)
			matchTxt := "● " + td.trigger
			if !isAct {
				matchTxt = "  " + td.trigger
			}
			st := StyleMuted
			if isAct {
				st = StyleButtonPrimary
			}
			if focused {
				st = StyleFocus
			}
			pills = append(pills, st.Render(matchTxt))
			ctx.focusables = append(ctx.focusables, Focusable{
				ID:        fid,
				Kind:      "tab",
				Label:     td.trigger,
				MatchText: matchTxt,
				StateKey:  stateKey,
				TabValue:  td.val,
			})
		}
		if !foundActive {
			activeContent = defs[0].content
		}
		bar := strings.Join(pills, "  ")
		sep := StyleDivider.Render(strings.Repeat("─", maxInt(4, width)))
		body := renderStackChildren(activeContent, ctx, width, "column", "m", false)
		if strings.TrimSpace(ansi.Strip(body)) == "" {
			body = StyleMuted.Render("· No matching items in this view")
		}
		return lipgloss.JoinVertical(lipgloss.Left, bar, sep, body)

	case "Accordion":
		items, _ := node.Arg(0).([]any)
		accID := ctx.nextID("acc")
		var rows []string
		for idx, it := range items {
			if an, ok := it.(*parser.Node); ok && an.Type == "AccordionItem" {
				val := an.ArgString(0, fmt.Sprintf("%d", idx+1))
				trig := an.ArgString(1, "Section")
				cont, _ := an.Arg(2).([]any)
				stateKey := "__acc_" + accID + "_" + val
				expanded := idx == 0
				if v, exists := ctx.State[stateKey]; exists {
					expanded, _ = v.(bool)
				}
				fid := fmt.Sprintf("%s_%s", accID, val)
				focused := ctx.isFocused(fid)
				arrow := "▸ "
				if expanded {
					arrow = "▾ "
				}
				matchTxt := arrow + trig
				st := StyleHeader
				if focused {
					st = StyleFocus
				}
				ctx.focusables = append(ctx.focusables, Focusable{
					ID:        fid,
					Kind:      "accordion",
					Label:     trig,
					MatchText: matchTxt,
					StateKey:  stateKey,
					Checked:   expanded,
				})
				row := st.Render(matchTxt)
				if expanded {
					body := renderStackChildren(cont, ctx, maxInt(16, width-3), "column", "s", false)
					if strings.TrimSpace(ansi.Strip(body)) == "" {
						body = StyleMuted.Render("(empty)")
					}
					row += "\n" + lipgloss.NewStyle().
						Border(lipgloss.NormalBorder(), false, false, false, true).
						BorderForeground(ColorBorder).
						PaddingLeft(1).
						Render(body)
				}
				rows = append(rows, row)
			}
		}
		if len(rows) == 0 {
			return ""
		}
		return strings.Join(rows, "\n")

	case "Steps":
		items, _ := node.Arg(0).([]any)
		var rows []string
		for idx, it := range items {
			if sn, ok := it.(*parser.Node); ok && sn.Type == "StepsItem" {
				title := sn.ArgString(0, "")
				details := sn.ArgString(1, "")
				badge := lipgloss.NewStyle().Foreground(ColorAccent).Bold(true).Render(fmt.Sprintf("%d.", idx+1))
				line := badge + " " + StyleBold.Render(title)
				if details != "" {
					line += "\n   " + StyleMuted.Render(details)
				}
				rows = append(rows, line)
			}
		}
		return strings.Join(rows, "\n")

	case "Carousel":
		items, _ := node.Arg(0).([]any)
		return renderGridNodes(items, ctx, width, minInt(3, maxInt(1, len(items))), 2)

	case "Text", "TextContent":
		txt := anyToString(node.Arg(0))
		size := node.ArgString(1, "default")
		if txt == "" {
			return ""
		}
		st := StyleText
		switch size {
		case "large", "large-heavy", "heading":
			st = StyleHeader
		case "small-heavy":
			st = StyleSubtitle
		case "small":
			st = StyleMuted
		}
		return st.Width(width).Render(txt)

	case "BoldText":
		txt := anyToString(node.Arg(0))
		if txt == "" {
			return ""
		}
		return StyleBold.Width(width).Render(txt)

	case "Label":
		txt := anyToString(node.Arg(0))
		if txt == "" {
			return ""
		}
		return StyleSubtitle.Render(txt)

	case "Markdown", "MarkDownRenderer":
		return renderMarkdown(anyToString(node.Arg(0)), width)

	case "CodeBlock":
		lang := node.ArgString(0, "text")
		code := anyToString(node.Arg(1))
		hdr := lipgloss.NewStyle().Foreground(ColorAccentHi).Bold(true).Render("[" + lang + "]")
		return StyleCodeBox.Width(maxInt(16, width-2)).Render(hdr + "\n" + code)

	case "Image", "ImageBlock":
		return renderImageNode(node, ctx, width)

	case "ImageGallery":
		imgs, _ := node.Arg(0).([]any)
		var wrapped []*parser.Node
		for _, it := range imgs {
			switch v := it.(type) {
			case *parser.Node:
				wrapped = append(wrapped, v)
			case map[string]any:
				src := anyToString(v["src"])
				alt := anyToString(v["alt"])
				wrapped = append(wrapped, &parser.Node{Type: "ImageBlock", Args: []any{src, alt}})
			case string:
				wrapped = append(wrapped, &parser.Node{Type: "ImageBlock", Args: []any{v, ""}})
			}
		}
		anyList := make([]any, len(wrapped))
		for i, w := range wrapped {
			anyList[i] = w
		}
		return renderGridNodes(anyList, ctx, width, minInt(3, maxInt(1, len(anyList))), 2)

	case "Icon":
		return renderIconGlyph(node.ArgString(0, ""))

	case "IconText":
		icon := renderIconFromArg(node.Arg(0))
		txt := anyToString(node.Arg(1))
		if icon != "" {
			return StyleText.Render(icon + " " + txt)
		}
		return StyleText.Render(txt)

	case "ImageText", "ImageTextLarge":
		imgNode, _ := node.Arg(0).(*parser.Node)
		title := anyToString(node.Arg(1))
		sub := anyToString(node.Arg(2))
		var parts []string
		if imgNode != nil {
			parts = append(parts, renderImageNode(imgNode, ctx, minInt(width, 28)))
		}
		if title != "" {
			parts = append(parts, StyleBold.Render(title))
		}
		if sub != "" {
			parts = append(parts, StyleMuted.Render(sub))
		}
		return strings.Join(parts, "\n")

	case "Stat", "Metric":
		lbl := node.ArgString(0, "")
		val := anyToString(node.Arg(1))
		delta := node.ArgString(2, "")
		trend := node.ArgString(3, "neutral")
		lines := []string{
			StyleStatLabel.Render(lbl),
			StyleStatVal.Render(val),
		}
		if delta != "" {
			arrow := ""
			st := StyleMuted
			switch trend {
			case "up":
				arrow = "▲ "
				st = StyleStatUp
			case "down":
				arrow = "▼ "
				st = StyleStatDown
			}
			lines = append(lines, st.Render(arrow+delta))
		}
		return StyleStatBox.Width(maxInt(14, width-2)).Render(strings.Join(lines, "\n"))

	case "MetricIndicatorInline", "MetricIndicatorWithStrikethrough":
		val := anyToString(node.Arg(0))
		lbl := anyToString(node.Arg(1))
		if lbl != "" {
			return StyleStatVal.Render(val) + " " + StyleMuted.Render(lbl)
		}
		return StyleStatVal.Render(val)

	case "Badge", "Tag", "IconTag":
		txt := anyToString(node.Arg(0))
		variant := node.ArgString(1, "neutral")
		if node.Type == "Tag" {
			if v3 := node.ArgString(3, ""); v3 != "" {
				variant = v3
			} else if v1 := node.ArgString(1, ""); v1 == "green" || v1 == "success" {
				variant = "success"
			} else if v1 == "red" || v1 == "danger" {
				variant = "danger"
			} else if v1 == "warning" || v1 == "yellow" {
				variant = "warning"
			} else if v1 == "info" || v1 == "blue" {
				variant = "info"
			}
		}
		return badgeStyle(variant).Render(txt)

	case "TagBlock":
		tags, _ := node.Arg(0).([]any)
		var out []string
		for _, tg := range tags {
			if tn, ok := tg.(*parser.Node); ok {
				out = append(out, renderNode(tn, ctx, width))
			} else if tg != nil {
				out = append(out, StyleBadgeNeutral.Render(anyToString(tg)))
			}
		}
		return strings.Join(out, " ")

	case "Progress":
		lbl := node.ArgString(0, "Progress")
		val := toFloat64(node.Arg(1))
		maxV := 100.0
		if m, ok := node.Arg(2).(float64); ok && m > 0 {
			maxV = m
		}
		ratio := math.Max(0, math.Min(1, val/maxV))
		pct := fmt.Sprintf("%3d%%", int(math.Round(ratio*100)))
		barW := maxInt(12, minInt(40, width-4))
		filled := int(math.Round(ratio * float64(barW)))
		empty := barW - filled
		bar := lipgloss.NewStyle().Foreground(ColorSuccess).Render(strings.Repeat("█", filled)) +
			lipgloss.NewStyle().Foreground(lipgloss.Color("#292E3D")).Render(strings.Repeat("░", empty))
		top := StyleSubtitle.Render(lbl) + "  " + StyleStatVal.Render(pct)
		return top + "\n" + bar

	case "Callout", "TextCallout":
		variant := node.ArgString(0, "info")
		title := node.ArgString(1, "")
		desc := node.ArgString(2, "")
		if vis, ok := node.Arg(3).(bool); ok && !vis {
			return ""
		}
		accent := ColorAccent
		icon := "ℹ "
		switch variant {
		case "success":
			accent = ColorSuccess
			icon = "✓ "
		case "warning":
			accent = ColorWarning
			icon = "⚠ "
		case "error", "danger":
			accent = ColorDanger
			icon = "✕ "
		case "neutral":
			accent = ColorMuted
			icon = "• "
		}
		bar := lipgloss.NewStyle().
			Border(lipgloss.ThickBorder(), false, false, false, true).
			BorderForeground(accent).
			PaddingLeft(1).
			Width(maxInt(16, width-2))
		body := lipgloss.NewStyle().Foreground(accent).Bold(true).Render(icon + title)
		if desc != "" {
			body += "\n" + StyleText.Render(desc)
		}
		return bar.Render(body)

	case "List", "ListBlock":
		items, _ := node.Arg(0).([]any)
		variant := node.ArgString(1, "bullet")
		var rows []string
		for idx, it := range items {
			if ln, ok := it.(*parser.Node); ok && ln.Type == "ListItem" {
				title := ln.ArgString(0, "")
				sub := ln.ArgString(1, "")
				actLbl := ln.ArgString(3, "")
				act, _ := ln.Arg(4).(*parser.Action)
				marker := "• "
				if variant == "number" {
					marker = fmt.Sprintf("%d. ", idx+1)
				}
				line := lipgloss.NewStyle().Foreground(ColorAccent).Render(marker)
				if act != nil {
					fid := ctx.nextID("listitem")
					focused := ctx.isFocused(fid)
					matchTxt := title
					if actLbl != "" {
						matchTxt = title + " [" + actLbl + "]"
					}
					st := StyleButtonSecondary
					if ctx.isActive(fid) {
						st = StyleButtonActive
					} else if focused {
						st = StyleFocus
					}
					line += st.Render(matchTxt)
					ctx.focusables = append(ctx.focusables, Focusable{
						ID:        fid,
						Kind:      "button",
						Label:     title,
						MatchText: matchTxt,
						Action:    act,
						FormName:  ctx.currentForm,
					})
				} else {
					line += StyleText.Render(title)
				}
				if sub != "" {
					line += "\n" + strings.Repeat(" ", len(marker)) + StyleMuted.Render(sub)
				}
				rows = append(rows, line)
			} else if it != nil {
				rows = append(rows, lipgloss.NewStyle().Foreground(ColorAccent).Render("• ")+StyleText.Render(anyToString(it)))
			}
		}
		if len(rows) == 0 {
			return StyleMuted.Render("(empty list)")
		}
		return strings.Join(rows, "\n")

	case "EntityList":
		items, _ := node.Arg(0).([]any)
		var rows []string
		for _, it := range items {
			if m, ok := it.(map[string]any); ok {
				l := anyToString(m["left"])
				r := anyToString(m["right"])
				gap := maxInt(2, width-runewidth.StringWidth(l)-runewidth.StringWidth(r)-2)
				rows = append(rows, StyleMuted.Render(l)+strings.Repeat(" ", gap)+StyleStatVal.Render(r))
			}
		}
		return strings.Join(rows, "\n")

	case "Table":
		return renderTable(node, ctx, width)

	case "BarChart", "HorizontalBarChart":
		return renderBarChart(node, width)

	case "LineChart":
		return renderLineChart(node, width, false)

	case "AreaChart":
		return renderLineChart(node, width, true)

	case "Sparkline":
		return renderSparkline(node, width)

	case "PieChart", "RadialChart", "SingleStackedBarChart":
		return renderPieChart(node, width)

	case "VisualCardBlock", "CompositeCardBlock", "OverviewCardBlock", "SnippetCardBlock", "ContextCardBlock":
		items, _ := node.Arg(0).([]any)
		cols := minInt(3, maxInt(1, len(items)))
		return renderGridNodes(items, ctx, width, cols, 2)

	case "VisualCardItem":
		imgNode, _ := node.Arg(0).(*parser.Node)
		bodyNode, _ := node.Arg(1).(*parser.Node)
		tagNode, _ := node.Arg(2).(*parser.Node)
		var parts []string
		innerW := maxInt(16, width-6)
		if imgNode != nil {
			parts = append(parts, renderNode(imgNode, ctx, innerW))
		}
		if bodyNode != nil {
			parts = append(parts, renderNode(bodyNode, ctx, innerW))
		}
		if tagNode != nil {
			parts = append(parts, renderNode(tagNode, ctx, innerW))
		}
		return StyleCardCompact.Width(maxInt(18, width-2)).Render(strings.Join(parts, "\n"))

	case "CompositeCardItem":
		hdr, _ := node.Arg(0).(*parser.Node)
		body, _ := node.Arg(1).([]any)
		footer, _ := node.Arg(2).(*parser.Node)
		innerW := maxInt(16, width-6)
		var parts []string
		if hdr != nil {
			parts = append(parts, renderNode(hdr, ctx, innerW))
		}
		if b := renderStackChildren(body, ctx, innerW, "column", "s", false); b != "" {
			parts = append(parts, b)
		}
		if footer != nil {
			parts = append(parts, renderNode(footer, ctx, innerW))
		}
		return StyleCardCompact.Width(maxInt(18, width-2)).Render(strings.Join(parts, "\n"))

	case "OverviewCardItem", "ContextCardItem", "SnippetCardItem":
		innerW := maxInt(16, width-6)
		var parts []string
		for _, a := range node.Args {
			switch v := a.(type) {
			case *parser.Node:
				if s := renderNode(v, ctx, innerW); s != "" {
					parts = append(parts, s)
				}
			case string:
				if v != "" {
					parts = append(parts, StyleBold.Width(innerW).Render(v))
				}
			}
		}
		return StyleCardCompact.Width(maxInt(18, width-2)).Render(strings.Join(parts, "\n"))

	case "Button", "RowAction":
		lbl := node.ArgString(0, "Button")
		act, _ := node.Arg(1).(*parser.Action)
		variant := node.ArgString(2, "primary")
		btype := node.ArgString(3, "normal")
		disabled, _ := node.Arg(5).(bool)
		return renderButton(lbl, act, variant, btype, disabled, ctx)

	case "IconButton":
		name := node.ArgString(0, "Action")
		icon := renderIconFromArg(node.Arg(1))
		act, _ := node.Arg(2).(*parser.Action)
		variant := node.ArgString(3, "secondary")
		lbl := strings.TrimSpace(icon + " " + name)
		return renderButton(lbl, act, variant, "normal", false, ctx)

	case "Buttons":
		btns, _ := node.Arg(0).([]any)
		dir := node.ArgString(1, "row")
		var out []string
		for _, b := range btns {
			if bn, ok := b.(*parser.Node); ok {
				out = append(out, renderNode(bn, ctx, width))
			}
		}
		if len(out) == 0 {
			return ""
		}
		if dir == "column" {
			return strings.Join(out, "\n")
		}
		return wrapHorizontalItems(out, width, 2)

	case "OptionCards":
		items, _ := node.Arg(1).([]any)
		if len(items) == 0 {
			items, _ = node.Arg(0).([]any)
		}
		return renderGridNodes(items, ctx, width, minInt(3, maxInt(1, len(items))), 2)

	case "OptionCard":
		title := node.ArgString(0, "Option")
		sub := node.ArgString(1, "")
		act, _ := node.Arg(3).(*parser.Action)
		btn := renderButton(title, act, "secondary", "normal", false, ctx)
		if sub != "" {
			return btn + "\n" + StyleMuted.Render("  "+sub)
		}
		return btn

	case "Chips":
		name := node.ArgString(0, "chips")
		chipType := node.ArgString(1, "multiple")
		items, _ := node.Arg(2).([]any)
		rules, _ := node.Arg(3).(map[string]any)
		bvar := node.Bindings[4]
		if bvar == "" {
			bvar = node.Bindings[5]
		}
		fallback := node.Arg(4)
		if fallback == nil {
			fallback = node.Arg(5)
		}
		curVal := ctx.getFieldValue(name, bvar, fallback)
		ctx.registerField(name, "chips", curVal, rules, bvar)

		var pills []string
		for _, it := range items {
			if cn, ok := it.(*parser.Node); ok && cn.Type == "ChipItem" {
				val := anyToString(cn.Arg(0))
				lbl := cn.ArgString(1, val)
				disabled, _ := cn.Arg(3).(bool)
				selected := isChipSelected(curVal, val)
				fid := ctx.nextID("chip")
				focused := ctx.isFocused(fid)
				dot := "○ "
				if selected {
					dot = "● "
				}
				matchTxt := dot + lbl
				st := StyleChip
				if selected {
					st = StyleChipSelected
				}
				if disabled {
					st = StyleButtonDisabled
				} else if ctx.isActive(fid) {
					st = StyleButtonActive
				} else if focused {
					st = StyleFocus
				}
				if !disabled {
					ctx.focusables = append(ctx.focusables, Focusable{
						ID:         fid,
						Kind:       "chip",
						Name:       name,
						ItemName:   val,
						Label:      lbl,
						MatchText:  matchTxt,
						ChipType:   chipType,
						BindingVar: bvar,
						FormName:   ctx.currentForm,
						Value:      curVal,
						Checked:    selected,
						Rules:      rules,
					})
				}
				pills = append(pills, st.Render(matchTxt))
			}
		}
		if len(pills) == 0 {
			return ""
		}
		return wrapHorizontalItems(pills, width, 1)

	case "Slider":
		name := node.ArgString(0, "slider")
		minV := toFloat64(node.Arg(2))
		maxV := 100.0
		if m, ok := node.Arg(3).(float64); ok && m > minV {
			maxV = m
		}
		step := 1.0
		if s, ok := node.Arg(4).(float64); ok && s > 0 {
			step = s
		}
		label := node.ArgString(6, name)
		rules, _ := node.Arg(7).(map[string]any)
		bvar := node.Bindings[8]
		defVal := node.Arg(5)
		if node.Arg(8) != nil {
			defVal = node.Arg(8)
		}
		curRaw := ctx.getFieldValue(name, bvar, defVal)
		curVal := extractSliderNum(curRaw, minV)
		if curVal < minV {
			curVal = minV
		}
		if curVal > maxV {
			curVal = maxV
		}
		ctx.registerField(name, "slider", curVal, rules, bvar)

		trackW := maxInt(12, minInt(28, width-20))
		ratio := (curVal - minV) / maxV
		if maxV > minV {
			ratio = (curVal - minV) / (maxV - minV)
		}
		knob := int(math.Round(ratio * float64(trackW-1)))
		var track strings.Builder
		track.WriteByte('[')
		for i := 0; i < trackW; i++ {
			if i == knob {
				track.WriteRune('●')
			} else if i < knob {
				track.WriteRune('━')
			} else {
				track.WriteRune('─')
			}
		}
		track.WriteByte(']')
		matchTxt := fmt.Sprintf("%s %s", track.String(), formatCompactNum(curVal))
		fid := ctx.nextID("slider")
		focused := ctx.isFocused(fid)
		st := StyleText
		if focused {
			st = StyleFocus
		}
		ctx.focusables = append(ctx.focusables, Focusable{
			ID:         fid,
			Kind:       "slider",
			Name:       name,
			Label:      label,
			MatchText:  matchTxt,
			BindingVar: bvar,
			FormName:   ctx.currentForm,
			Value:      curVal,
			SliderMin:  minV,
			SliderMax:  maxV,
			SliderStep: step,
			Rules:      rules,
		})
		return StyleSubtitle.Render(label) + "\n" + st.Render(matchTxt)

	case "Input", "TextArea":
		name := node.ArgString(0, "input")
		placeholder := node.ArgString(1, "Enter text...")
		itype := "text"
		var rules map[string]any
		valIdx := 2
		if node.Type == "Input" {
			itype = node.ArgString(2, "text")
			rules, _ = node.Arg(3).(map[string]any)
			valIdx = 4
		} else {
			rules, _ = node.Arg(2).(map[string]any)
			valIdx = 3
		}
		bvar := node.Bindings[valIdx]
		curVal := ctx.getFieldValue(name, bvar, node.Arg(valIdx))
		ctx.registerField(name, "input", curVal, rules, bvar)

		valStr := anyToString(curVal)
		isEmpty := valStr == ""
		display := valStr
		if isEmpty {
			display = placeholder
		} else if itype == "password" {
			display = strings.Repeat("•", len([]rune(valStr)))
		}
		innerW := maxInt(18, minInt(48, width-6))
		if runewidth.StringWidth(display) > innerW {
			display = runewidth.Truncate(display, innerW, "…")
		}
		matchTxt := "✎ " + display
		fid := ctx.nextID("input")
		focused := ctx.isFocused(fid)
		st := StyleInput
		if focused {
			st = StyleInputFocus
		}
		if isEmpty && !focused {
			st = st.Foreground(ColorMuted)
		}
		if node.Type == "TextArea" {
			st = st.Height(3)
		}
		rendered := st.Width(innerW + 4).Render(matchTxt)
		if errMsg := ctx.ValidationErrors[name]; errMsg != "" {
			rendered += "\n" + StyleError.Render("  ! "+errMsg)
		}
		kind := "input"
		if node.Type == "TextArea" {
			kind = "textarea"
		}
		ctx.focusables = append(ctx.focusables, Focusable{
			ID:         fid,
			Kind:       kind,
			Name:       name,
			Label:      name,
			MatchText:  matchTxt,
			Rules:      rules,
			BindingVar: bvar,
			FormName:   ctx.currentForm,
			Value:      curVal,
		})
		return rendered

	case "Checkbox", "Toggle":
		name := node.ArgString(0, "check")
		lbl := node.ArgString(1, name)
		defChecked, _ := node.Arg(2).(bool)
		bvar := node.Bindings[3]
		fallback := any(defChecked)
		if node.Arg(3) != nil {
			fallback = node.Arg(3)
		}
		cur := ctx.getFieldValue(name, bvar, fallback)
		checked, _ := cur.(bool)
		ctx.registerField(name, "checkbox", checked, nil, bvar)

		box := "[ ]"
		if checked {
			box = "[✓]"
		}
		if node.Type == "Toggle" {
			if checked {
				box = "[● ON ]"
			} else {
				box = "[○ OFF]"
			}
		}
		matchTxt := box + " " + lbl
		fid := ctx.nextID("chk")
		focused := ctx.isFocused(fid)
		st := StyleText
		if checked {
			st = StyleStatUp
		}
		if focused {
			st = StyleFocus
		}
		ctx.focusables = append(ctx.focusables, Focusable{
			ID:         fid,
			Kind:       "checkbox",
			Name:       name,
			Label:      lbl,
			MatchText:  matchTxt,
			BindingVar: bvar,
			FormName:   ctx.currentForm,
			Checked:    checked,
		})
		return st.Render(matchTxt)

	case "CheckBoxGroup", "SwitchGroup":
		groupName := node.ArgString(0, "group")
		items, _ := node.Arg(1).([]any)
		// SwitchGroup has (name, items, variant?, value?), CheckBoxGroup has (name, items, rules?, value?)
		bvar := node.Bindings[3]
		curMap, _ := ctx.getFieldValue(groupName, bvar, node.Arg(3)).(map[string]any)
		if curMap == nil {
			curMap = make(map[string]any)
		}
		var rows []string
		for _, it := range items {
			if in, ok := it.(*parser.Node); ok {
				lbl := in.ArgString(0, "")
				iname := in.ArgString(2, lbl)
				def, _ := in.Arg(3).(bool)
				checked := def
				if v, ok := curMap[iname].(bool); ok {
					checked = v
				}
				box := "[ ]"
				if checked {
					box = "[✓]"
				}
				if node.Type == "SwitchGroup" {
					if checked {
						box = "[●]"
					} else {
						box = "[○]"
					}
				}
				matchTxt := box + " " + lbl
				fid := ctx.nextID("chkgrp")
				focused := ctx.isFocused(fid)
				st := StyleText
				if checked {
					st = StyleStatUp
				}
				if focused {
					st = StyleFocus
				}
				ctx.focusables = append(ctx.focusables, Focusable{
					ID:         fid,
					Kind:       "checkbox_group_item",
					Name:       groupName,
					ItemName:   iname,
					Label:      lbl,
					MatchText:  matchTxt,
					BindingVar: bvar,
					FormName:   ctx.currentForm,
					Checked:    checked,
				})
				rows = append(rows, st.Render(matchTxt))
			}
		}
		return strings.Join(rows, "\n")

	case "RadioGroup":
		groupName := node.ArgString(0, "radio")
		items, _ := node.Arg(1).([]any)
		rules, _ := node.Arg(2).(map[string]any)
		bvar := node.Bindings[3]
		curVal := ctx.getFieldValue(groupName, bvar, node.Arg(3))
		ctx.registerField(groupName, "radio", curVal, rules, bvar)

		var rows []string
		for _, it := range items {
			if rn, ok := it.(*parser.Node); ok && rn.Type == "RadioItem" {
				lbl := rn.ArgString(0, "")
				desc := rn.ArgString(1, "")
				val := rn.ArgString(2, lbl)
				selected := anyToString(curVal) == val
				dot := "( )"
				if selected {
					dot = "(●)"
				}
				matchTxt := dot + " " + lbl
				fid := ctx.nextID("radio")
				focused := ctx.isFocused(fid)
				st := StyleText
				if selected {
					st = StyleStatUp
				}
				if focused {
					st = StyleFocus
				}
				ctx.focusables = append(ctx.focusables, Focusable{
					ID:         fid,
					Kind:       "radio_item",
					Name:       groupName,
					ItemName:   val,
					Label:      lbl,
					MatchText:  matchTxt,
					BindingVar: bvar,
					FormName:   ctx.currentForm,
					Checked:    selected,
					Rules:      rules,
				})
				line := st.Render(matchTxt)
				if desc != "" {
					line += "  " + StyleMuted.Render(desc)
				}
				rows = append(rows, line)
			}
		}
		return strings.Join(rows, "\n")

	case "Select":
		name := node.ArgString(0, "select")
		items, _ := node.Arg(1).([]any)
		placeholder := node.ArgString(2, "Choose...")
		rules, _ := node.Arg(3).(map[string]any)
		bvar := node.Bindings[4]
		curVal := ctx.getFieldValue(name, bvar, node.Arg(4))
		ctx.registerField(name, "select", curVal, rules, bvar)

		var opts []SelectOption
		curLabel := ""
		for _, it := range items {
			if sn, ok := it.(*parser.Node); ok && sn.Type == "SelectItem" {
				ov := anyToString(sn.Arg(0))
				ol := sn.ArgString(1, ov)
				opts = append(opts, SelectOption{Value: ov, Label: ol})
				if curVal != nil && anyToString(curVal) == ov {
					curLabel = ol
				}
			}
		}
		display := curLabel
		if display == "" && curVal != nil && anyToString(curVal) != "" {
			display = anyToString(curVal)
		}
		if display == "" {
			display = placeholder
		}
		matchTxt := "▾ " + display
		fid := ctx.nextID("sel")
		focused := ctx.isFocused(fid)
		st := lipgloss.NewStyle().
			Foreground(ColorAccent).
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ColorBorder).
			Padding(0, 1)
		if focused {
			st = StyleFocus
		}
		rendered := st.Render(matchTxt)
		if errMsg := ctx.ValidationErrors[name]; errMsg != "" {
			rendered += "\n" + StyleError.Render("  ! "+errMsg)
		}
		ctx.focusables = append(ctx.focusables, Focusable{
			ID:         fid,
			Kind:       "select",
			Name:       name,
			Label:      name,
			MatchText:  matchTxt,
			Options:    opts,
			Rules:      rules,
			BindingVar: bvar,
			FormName:   ctx.currentForm,
			Value:      curVal,
		})
		return rendered

	case "Form":
		fname := node.ArgString(0, "form")
		buttons, _ := node.Arg(1).(*parser.Node)
		fields, _ := node.Arg(2).([]any)
		// Also support fixtures shape Form(name, children) where arg 1 is []any
		if buttons == nil {
			if altFields, ok := node.Arg(1).([]any); ok {
				fields = altFields
			}
		}
		prev := ctx.currentForm
		ctx.currentForm = fname
		var parts []string
		if len(fields) > 0 {
			if fBody := renderStackChildren(fields, ctx, width, "column", "m", false); fBody != "" {
				parts = append(parts, fBody)
			}
		}
		if buttons != nil {
			if bBody := renderNode(buttons, ctx, width); bBody != "" {
				parts = append(parts, bBody)
			}
		}
		ctx.currentForm = prev
		return strings.Join(parts, "\n\n")

	case "FormControl":
		lbl := node.ArgString(0, "")
		inp, _ := node.Arg(1).(*parser.Node)
		hint := node.ArgString(2, "")
		var parts []string
		if lbl != "" {
			parts = append(parts, StyleSubtitle.Render(lbl))
		}
		if inp != nil {
			parts = append(parts, renderNode(inp, ctx, width))
		}
		if hint != "" {
			parts = append(parts, StyleMuted.Render(hint))
		}
		return strings.Join(parts, "\n")

	case "FollowUpBlock":
		items, _ := node.Arg(0).([]any)
		var out []string
		for _, it := range items {
			if fn, ok := it.(*parser.Node); ok && fn.Type == "FollowUpItem" {
				txt := fn.ArgString(0, "")
				fid := ctx.nextID("followup")
				focused := ctx.isFocused(fid)
				matchTxt := "↳ " + txt
				st := StyleButtonSecondary
				if ctx.isActive(fid) {
					st = StyleButtonActive
				} else if focused {
					st = StyleFocus
				}
				ctx.focusables = append(ctx.focusables, Focusable{
					ID:        fid,
					Kind:      "button",
					Label:     txt,
					MatchText: matchTxt,
					Variant:   "secondary",
					FormName:  ctx.currentForm,
				})
				out = append(out, st.Render(matchTxt))
			}
		}
		return strings.Join(out, "\n")

	case "Modal":
		title := node.ArgString(0, "Details")
		open, _ := node.Arg(1).(bool)
		if !open {
			return ""
		}
		children, _ := node.Arg(2).([]any)
		ctx.declarativeModal = &state.ModalState{
			Open:      true,
			Title:     title,
			BodyNodes: children,
			StateVar:  node.Bindings[1],
		}
		return ""

	default:
		// Graceful fallback for any unknown component: render readable content instead of blank space.
		var parts []string
		for _, a := range node.Args {
			switch v := a.(type) {
			case *parser.Node:
				if s := renderNode(v, ctx, width); s != "" {
					parts = append(parts, s)
				}
			case []any:
				if s := renderStackChildren(v, ctx, width, "column", "s", false); s != "" {
					parts = append(parts, s)
				}
			case string:
				if v != "" {
					parts = append(parts, StyleText.Width(width).Render(v))
				}
			}
		}
		if len(parts) == 0 {
			return StyleBadgeNeutral.Render(node.Type)
		}
		return strings.Join(parts, "\n")
	}
}

func renderButton(lbl string, act *parser.Action, variant, btype string, disabled bool, ctx *RenderContext) string {
	fid := ctx.nextID("btn")
	focused := ctx.isFocused(fid)
	prefix := "▸ "
	if ctx.isActive(fid) {
		prefix = "⚡ "
	} else if disabled {
		prefix = "· "
	}
	matchTxt := prefix + lbl
	st := StyleButtonPrimary
	if disabled {
		st = StyleButtonDisabled
	} else if ctx.isActive(fid) {
		st = StyleButtonActive
	} else if btype == "destructive" || variant == "danger" {
		st = StyleButtonDanger
	} else if variant == "success" {
		st = StyleButtonSuccess
	} else if variant == "secondary" {
		st = StyleButtonSecondary
	} else if variant == "tertiary" || variant == "ghost" {
		st = StyleButtonTertiary
	}
	if focused && !disabled {
		st = StyleFocus
	}
	if !disabled {
		ctx.focusables = append(ctx.focusables, Focusable{
			ID:        fid,
			Kind:      "button",
			Label:     lbl,
			MatchText: matchTxt,
			Action:    act,
			Variant:   variant,
			Disabled:  disabled,
			FormName:  ctx.currentForm,
		})
	}
	return st.Render(matchTxt)
}

func renderImageNode(node *parser.Node, ctx *RenderContext, width int) string {
	arg0 := node.ArgString(0, "")
	arg1 := node.ArgString(1, "")
	src, alt := arg1, arg0
	if node.Type == "ImageBlock" || looksLikeMediaURL(arg0) && !looksLikeMediaURL(arg1) {
		src, alt = arg0, arg1
	}
	cols := maxInt(12, minInt(44, width))
	maxRows := maxInt(6, minInt(12, cols/2))
	rendered, status := ctx.ImageCache.RenderCached(src, alt, cols, maxRows)
	if status == media.StatusMissing && ctx.ImageCache.MarkLoading(src) {
		ctx.queueImage(src, cols, maxRows)
	}
	if status == media.StatusReady && alt != "" {
		capW := maxInt(cols, minInt(width, 32))
		caption := StyleMuted.Width(capW).Render(alt)
		return rendered + "\n" + caption
	}
	return rendered
}

func looksLikeMediaURL(s string) bool {
	return strings.HasPrefix(s, "http://") ||
		strings.HasPrefix(s, "https://") ||
		strings.HasPrefix(s, "file://") ||
		strings.HasPrefix(s, "/") ||
		strings.HasPrefix(s, "./")
}

func renderStackChildren(children []any, ctx *RenderContext, width int, dir, gap string, wrap bool) string {
	if len(children) == 0 {
		return ""
	}
	if dir == "row" {
		const minCardW = 24
		// Determine if children are heavy cards/blocks or compact pills/inputs
		hasCards := false
		for _, ch := range children {
			if cn, ok := ch.(*parser.Node); ok {
				if cn.Type == "Card" || cn.Type == "VisualCardItem" || cn.Type == "CompositeCardItem" || cn.Type == "Stat" {
					hasCards = true
					break
				}
			}
		}
		maxPerRow := len(children)
		if hasCards {
			maxPerRow = maxInt(1, width/minCardW)
		} else if wrap {
			maxPerRow = maxInt(1, width/18)
		}
		if maxPerRow < len(children) {
			return renderGridNodes(children, ctx, width, maxPerRow, 2)
		}

		n := maxInt(1, len(children))
		childW := maxInt(14, (width-(n-1)*2)/n)
		var rendered []string
		for _, ch := range children {
			if s := renderChildItem(ch, ctx, childW); s != "" {
				rendered = append(rendered, s)
			}
		}
		if len(rendered) == 0 {
			return ""
		}
		return lipgloss.JoinHorizontal(lipgloss.Center, joinWithGap(rendered, "  ")...)
	}

	var rendered []string
	for _, ch := range children {
		if s := renderChildItem(ch, ctx, width); s != "" {
			rendered = append(rendered, s)
		}
	}
	if len(rendered) == 0 {
		return ""
	}
	sep := "\n\n"
	if gap == "none" || gap == "xs" || gap == "s" {
		sep = "\n"
	}
	return strings.Join(rendered, sep)
}

func renderChildItem(ch any, ctx *RenderContext, width int) string {
	if ch == nil {
		return ""
	}
	switch v := ch.(type) {
	case *parser.Node:
		return renderNode(v, ctx, width)
	case []any:
		return renderStackChildren(v, ctx, width, "column", "s", false)
	case string, float64, int, bool:
		txt := anyToString(v)
		if txt == "" {
			return ""
		}
		return StyleText.Width(width).Render(txt)
	}
	return ""
}

func renderGridNodes(children []any, ctx *RenderContext, width, cols, gap int) string {
	// Filter out nil or empty children before computing columns.
	var valid []any
	for _, ch := range children {
		if ch != nil {
			valid = append(valid, ch)
		}
	}
	if len(valid) == 0 {
		return ""
	}
	if cols < 1 {
		cols = 1
	}
	// Responsive auto-reduction so cards never collapse into unreadable slivers.
	for cols > 1 && (width-(cols-1)*gap)/cols < 22 {
		cols--
	}
	colW := maxInt(14, (width-(cols-1)*gap)/cols)

	var rows []string
	for i := 0; i < len(valid); i += cols {
		var rowCells []string
		maxH := 0
		for j := 0; j < cols && i+j < len(valid); j++ {
			cell := renderChildItem(valid[i+j], ctx, colW)
			if strings.TrimSpace(ansi.Strip(cell)) != "" {
				if h := lipgloss.Height(cell); h > maxH {
					maxH = h
				}
				rowCells = append(rowCells, cell)
			}
		}
		for k, rc := range rowCells {
			if maxH > 0 {
				rc = padCardToHeight(rc, maxH)
			}
			rowCells[k] = lipgloss.NewStyle().Width(colW).Height(maxH).Render(rc)
		}
		if len(rowCells) > 0 {
			rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Top, joinWithGap(rowCells, strings.Repeat(" ", gap))...))
		}
	}
	return strings.Join(rows, "\n\n")
}

func wrapHorizontalItems(items []string, width, gap int) string {
	if len(items) == 0 {
		return ""
	}
	var lines []string
	var cur []string
	curW := 0
	for _, item := range items {
		// Multi-line items (like bordered secondary buttons) are placed on horizontal rows directly.
		iw := lipgloss.Width(item)
		addW := iw
		if len(cur) > 0 {
			addW += gap
		}
		if len(cur) > 0 && curW+addW > width {
			lines = append(lines, lipgloss.JoinHorizontal(lipgloss.Center, joinWithGap(cur, strings.Repeat(" ", gap))...))
			cur = []string{item}
			curW = iw
		} else {
			cur = append(cur, item)
			curW += addW
		}
	}
	if len(cur) > 0 {
		lines = append(lines, lipgloss.JoinHorizontal(lipgloss.Center, joinWithGap(cur, strings.Repeat(" ", gap))...))
	}
	return strings.Join(lines, "\n")
}

func isChipSelected(curVal any, target string) bool {
	if curVal == nil {
		return false
	}
	if arr, ok := curVal.([]any); ok {
		for _, item := range arr {
			if anyToString(item) == target {
				return true
			}
		}
		return false
	}
	return anyToString(curVal) == target
}

func extractSliderNum(v any, fallback float64) float64 {
	if arr, ok := v.([]any); ok && len(arr) > 0 {
		return toFloat64(arr[0])
	}
	if n, ok := v.(float64); ok {
		return n
	}
	if n, ok := v.(int); ok {
		return float64(n)
	}
	return fallback
}

func renderIconFromArg(arg any) string {
	if n, ok := arg.(*parser.Node); ok && n.Type == "Icon" {
		return renderIconGlyph(n.ArgString(0, ""))
	}
	if s, ok := arg.(string); ok {
		return renderIconGlyph(s)
	}
	return ""
}

func renderIconGlyph(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "play", "play-circle":
		return "▶"
	case "star":
		return "★"
	case "heart", "bookmark":
		return "♥"
	case "plus", "plus-circle":
		return "+"
	case "check", "check-circle":
		return "✓"
	case "search":
		return "⌕"
	case "film", "clapperboard", "tv":
		return "🎬"
	case "flame", "trending-up":
		return "🔥"
	case "sparkles", "wand":
		return "✦"
	case "code", "terminal":
		return "⌘"
	case "git-branch", "git-pull-request":
		return "⎇"
	case "trash", "trash-2":
		return "✕"
	case "edit", "pencil":
		return "✎"
	case "external-link", "arrow-up-right":
		return "↗"
	case "copy":
		return "⧉"
	case "info":
		return "ℹ"
	case "alert-triangle":
		return "⚠"
	case "refresh-cw", "rotate-cw":
		return "↻"
	case "eye":
		return "◉"
	case "settings", "sliders":
		return "⚙"
	default:
		if name == "" {
			return "•"
		}
		return "•"
	}
}

func renderTable(node *parser.Node, ctx *RenderContext, width int) string {
	type colDef struct {
		label string
		data  []any
	}
	var cols []colDef
	if arr, ok := node.Arg(0).([]any); ok && len(arr) > 0 {
		if firstCol, ok := arr[0].(*parser.Node); ok && firstCol.Type == "Col" {
			for _, c := range arr {
				if cn, ok := c.(*parser.Node); ok && cn.Type == "Col" {
					d, _ := cn.Arg(1).([]any)
					cols = append(cols, colDef{label: cn.ArgString(0, ""), data: d})
				}
			}
		} else if rows, ok := node.Arg(1).([]any); ok {
			for ci, h := range arr {
				d := make([]any, len(rows))
				for ri, r := range rows {
					if rArr, ok := r.([]any); ok && ci < len(rArr) {
						d[ri] = rArr[ci]
					}
				}
				cols = append(cols, colDef{label: anyToString(h), data: d})
			}
		}
	}
	if len(cols) == 0 {
		return StyleMuted.Render("(empty table)")
	}

	rowCount := 0
	for _, c := range cols {
		if len(c.data) > rowCount {
			rowCount = len(c.data)
		}
	}
	if rowCount == 0 {
		return StyleMuted.Render("(no rows)")
	}

	colWidths := make([]int, len(cols))
	cells := make([][]string, len(cols))
	for ci, c := range cols {
		colWidths[ci] = runewidth.StringWidth(c.label)
		cells[ci] = make([]string, rowCount)
		for ri := 0; ri < rowCount; ri++ {
			var cellStr string
			if ri < len(c.data) {
				if cn, ok := c.data[ri].(*parser.Node); ok {
					cellStr = strings.ReplaceAll(renderNode(cn, ctx, maxInt(12, width/len(cols)-3)), "\n", " ")
				} else {
					cellStr = StyleText.Render(anyToString(c.data[ri]))
				}
			}
			cells[ci][ri] = cellStr
			w := runewidth.StringWidth(ansi.Strip(cellStr))
			if w > colWidths[ci] {
				colWidths[ci] = w
			}
		}
	}

	ncols := len(cols)
	overhead := 1 + ncols*3
	maxContent := maxInt(ncols*4, width-overhead)
	total := 0
	for _, w := range colWidths {
		total += w
	}
	if total > maxContent {
		scale := float64(maxContent) / float64(total)
		for ci := range colWidths {
			colWidths[ci] = maxInt(4, int(float64(colWidths[ci])*scale))
		}
	}

	borderLine := func(left, mid, right string) string {
		var b strings.Builder
		b.WriteString(left)
		for ci, w := range colWidths {
			b.WriteString(strings.Repeat("─", w+2))
			if ci < ncols-1 {
				b.WriteString(mid)
			} else {
				b.WriteString(right)
			}
		}
		return StyleTableBorder.Render(b.String())
	}

	padCell := func(styled string, w int) string {
		plain := ansi.Strip(styled)
		pw := runewidth.StringWidth(plain)
		if pw > w {
			return runewidth.Truncate(plain, w, "…")
		}
		return styled + strings.Repeat(" ", w-pw)
	}

	var out []string
	out = append(out, borderLine("┌", "┬", "┐"))

	var hdrRow strings.Builder
	hdrRow.WriteString(StyleTableBorder.Render("│"))
	for ci, c := range cols {
		hdrRow.WriteString(" " + padCell(StyleTableHeader.Render(c.label), colWidths[ci]) + " ")
		hdrRow.WriteString(StyleTableBorder.Render("│"))
	}
	out = append(out, hdrRow.String())
	out = append(out, borderLine("├", "┼", "┤"))

	for ri := 0; ri < rowCount; ri++ {
		var row strings.Builder
		row.WriteString(StyleTableBorder.Render("│"))
		for ci := 0; ci < ncols; ci++ {
			row.WriteString(" " + padCell(cells[ci][ri], colWidths[ci]) + " ")
			row.WriteString(StyleTableBorder.Render("│"))
		}
		out = append(out, row.String())
	}
	out = append(out, borderLine("└", "┴", "┘"))
	return strings.Join(out, "\n")
}

func renderMarkdown(md string, width int) string {
	var out []string
	inCode := false
	for _, raw := range strings.Split(md, "\n") {
		line := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inCode = !inCode
			if inCode {
				out = append(out, StyleMuted.Render("┌─ code ─"))
			} else {
				out = append(out, StyleMuted.Render("└────────"))
			}
			continue
		}
		if inCode {
			out = append(out, lipgloss.NewStyle().Foreground(ColorCode).Render("  "+line))
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			h := strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
			out = append(out, StyleHeader.Width(width).Render(h))
		} else if strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") {
			body := strings.TrimSpace(trimmed[2:])
			out = append(out, lipgloss.NewStyle().Foreground(ColorAccent).Render("• ")+renderInlineMarkdown(body, maxInt(8, width-2)))
		} else {
			out = append(out, renderInlineMarkdown(line, width))
		}
	}
	return strings.Join(out, "\n")
}

func renderInlineMarkdown(s string, width int) string {
	var out strings.Builder
	i := 0
	for i < len(s) {
		if i+1 < len(s) && s[i] == '*' && s[i+1] == '*' {
			end := strings.Index(s[i+2:], "**")
			if end >= 0 {
				boldTxt := s[i+2 : i+2+end]
				out.WriteString(StyleBold.Render(boldTxt))
				i += 4 + end
				continue
			}
		}
		if s[i] == '`' {
			end := strings.IndexByte(s[i+1:], '`')
			if end >= 0 {
				codeTxt := s[i+1 : i+1+end]
				out.WriteString(lipgloss.NewStyle().Foreground(ColorCode).Render(codeTxt))
				i += 2 + end
				continue
			}
		}
		// Plain run until next marker
		next := len(s)
		if idx := strings.Index(s[i:], "**"); idx > 0 && i+idx < next {
			next = i + idx
		}
		if idx := strings.IndexByte(s[i:], '`'); idx > 0 && i+idx < next {
			next = i + idx
		}
		if next == i {
			out.WriteByte(s[i])
			i++
		} else {
			out.WriteString(StyleText.Render(s[i:next]))
			i = next
		}
	}
	return lipgloss.NewStyle().Width(width).Render(out.String())
}

func badgeStyle(variant string) lipgloss.Style {
	switch variant {
	case "info":
		return StyleBadgeInfo
	case "success":
		return StyleBadgeSuccess
	case "warning":
		return StyleBadgeWarning
	case "danger", "error":
		return StyleBadgeDanger
	default:
		return StyleBadgeNeutral
	}
}

func joinWithGap(items []string, gap string) []string {
	var out []string
	for i, it := range items {
		if i > 0 {
			out = append(out, gap)
		}
		out = append(out, it)
	}
	return out
}

func padCardToHeight(rendered string, targetH int) string {
	lines := strings.Split(rendered, "\n")
	if len(lines) >= targetH || len(lines) < 3 {
		return rendered
	}
	firstPlain := strings.TrimSpace(ansi.Strip(lines[0]))
	lastPlain := strings.TrimSpace(ansi.Strip(lines[len(lines)-1]))
	if !(strings.HasPrefix(firstPlain, "╭") && strings.HasPrefix(lastPlain, "╰")) {
		return rendered
	}
	boxW := runewidth.StringWidth(lastPlain)
	if boxW < 4 {
		return rendered
	}
	borderSt := lipgloss.NewStyle().Foreground(ColorBorder)
	blankRow := borderSt.Render("│") + strings.Repeat(" ", boxW-2) + borderSt.Render("│")
	padCount := targetH - len(lines)
	out := make([]string, 0, targetH)
	out = append(out, lines[:len(lines)-1]...)
	for i := 0; i < padCount; i++ {
		out = append(out, blankRow)
	}
	out = append(out, lines[len(lines)-1])
	return strings.Join(out, "\n")
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
