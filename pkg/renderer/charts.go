package renderer

import (
	"fmt"
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
	"github.com/openui-hackathon/openui-go/pkg/parser"
)

type chartSeries struct {
	name   string
	values []float64
	color  lipgloss.Color
}

func extractLabels(arg any) []string {
	arr, ok := arg.([]any)
	if !ok {
		return nil
	}
	out := make([]string, len(arr))
	for i, v := range arr {
		out[i] = anyToString(v)
	}
	return out
}

func extractSeries(arg any) []chartSeries {
	arr, ok := arg.([]any)
	if !ok || len(arr) == 0 {
		return nil
	}
	// Check if arg is a flat array of numbers (e.g. Sparkline or simple BarChart)
	if _, isNum := arr[0].(float64); isNum {
		vals := make([]float64, len(arr))
		for i, v := range arr {
			vals[i] = toFloat64(v)
		}
		return []chartSeries{{name: "Value", values: vals, color: ChartPalette[0]}}
	}

	var out []chartSeries
	for idx, item := range arr {
		col := ChartPalette[idx%len(ChartPalette)]
		switch s := item.(type) {
		case *parser.Node:
			if s.Type == "Series" || s.Type == "Slice" {
				name := s.ArgString(0, fmt.Sprintf("Series %d", idx+1))
				var vals []float64
				if rawVals, ok := s.Arg(1).([]any); ok {
					vals = make([]float64, len(rawVals))
					for i, v := range rawVals {
						vals[i] = toFloat64(v)
					}
				} else if v, ok := s.Arg(1).(float64); ok {
					vals = []float64{v}
				}
				out = append(out, chartSeries{name: name, values: vals, color: col})
			}
		case map[string]any:
			name := anyToString(s["name"])
			if name == "" {
				name = anyToString(s["category"])
			}
			var vals []float64
			if rawVals, ok := s["values"].([]any); ok {
				for _, v := range rawVals {
					vals = append(vals, toFloat64(v))
				}
			}
			out = append(out, chartSeries{name: name, values: vals, color: col})
		}
	}
	return out
}

func toFloat64(v any) float64 {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0
		}
		return x
	case int:
		return float64(x)
	}
	return 0
}

func renderBarChart(node *parser.Node, width int) string {
	labels := extractLabels(node.Arg(0))
	series := extractSeries(node.Arg(1))
	if len(labels) == 0 || len(series) == 0 {
		return StyleMuted.Render("▁▃▅  Chart awaiting data...")
	}

	maxVal := 0.0
	for _, s := range series {
		for _, v := range s.values {
			if v > maxVal {
				maxVal = v
			}
		}
	}
	if maxVal <= 0 {
		maxVal = 1
	}

	labelW := 8
	for _, l := range labels {
		if w := runewidth.StringWidth(l); w > labelW {
			labelW = w
		}
	}
	if labelW > minInt(22, width/3) {
		labelW = maxInt(8, minInt(22, width/3))
	}

	valW := 8
	barMaxW := maxInt(10, width-labelW-valW-4)

	var lines []string
	if len(series) > 1 || (len(series) == 1 && series[0].name != "" && series[0].name != "Value") {
		lines = append(lines, renderChartLegend(series))
	}

	partials := []rune{'▏', '▎', '▍', '▌', '▋', '▊', '▉', '█'}
	for i, lbl := range labels {
		dispLbl := lbl
		if runewidth.StringWidth(dispLbl) > labelW {
			dispLbl = runewidth.Truncate(dispLbl, labelW, "…")
		}
		padLbl := dispLbl + strings.Repeat(" ", maxInt(0, labelW-runewidth.StringWidth(dispLbl)))

		for si, s := range series {
			var v float64
			if i < len(s.values) {
				v = s.values[i]
			}
			ratio := math.Max(0, math.Min(1, v/maxVal))
			units := ratio * float64(barMaxW)
			full := int(units)
			frac := units - float64(full)

			var barBuf strings.Builder
			barBuf.WriteString(strings.Repeat("█", full))
			if full < barMaxW && frac >= 0.125 {
				pidx := int(frac*8) - 1
				if pidx < 0 {
					pidx = 0
				}
				if pidx >= len(partials) {
					pidx = len(partials) - 1
				}
				barBuf.WriteRune(partials[pidx])
			} else if full == 0 && v > 0 {
				barBuf.WriteRune('▏')
			}

			barStyled := lipgloss.NewStyle().Foreground(s.color).Render(barBuf.String())
			lblCell := strings.Repeat(" ", labelW)
			if si == 0 {
				lblCell = StyleText.Render(padLbl)
			}
			valCell := StyleMuted.Render(formatCompactNum(v))
			lines = append(lines, fmt.Sprintf("%s %s %s", lblCell, barStyled, valCell))
		}
	}
	return strings.Join(lines, "\n")
}

func renderLineChart(node *parser.Node, width int, filled bool) string {
	labels := extractLabels(node.Arg(0))
	series := extractSeries(node.Arg(1))
	if len(series) == 0 || len(labels) == 0 {
		return StyleMuted.Render("∿  Line chart awaiting data...")
	}

	minV, maxV := math.Inf(1), math.Inf(-1)
	maxPoints := len(labels)
	for _, s := range series {
		if len(s.values) > maxPoints {
			maxPoints = len(s.values)
		}
		for _, v := range s.values {
			if v < minV {
				minV = v
			}
			if v > maxV {
				maxV = v
			}
		}
	}
	if math.IsInf(minV, 1) {
		return StyleMuted.Render("∿  No numeric data")
	}
	if maxV == minV {
		maxV = minV + 1
	}

	yAxisW := maxInt(len(formatCompactNum(maxV)), len(formatCompactNum(minV))) + 1
	plotCols := maxInt(16, minInt(64, width-yAxisW-3))
	plotRows := 6 // 6 terminal rows = 24 vertical Braille dots!
	pxW := plotCols * 2
	pxH := plotRows * 4

	// Braille dot bitmasks per (dx in 0..1, dy in 0..3)
	dotBits := [2][4]rune{
		{0x01, 0x02, 0x04, 0x40},
		{0x08, 0x10, 0x20, 0x80},
	}

	type cellPixel struct {
		mask  rune
		color lipgloss.Color
	}
	grid := make([][]cellPixel, plotRows)
	for r := 0; r < plotRows; r++ {
		grid[r] = make([]cellPixel, plotCols)
	}

	setDot := func(px, py int, col lipgloss.Color) {
		if px < 0 || px >= pxW || py < 0 || py >= pxH {
			return
		}
		cx := px / 2
		cy := py / 4
		grid[cy][cx].mask |= dotBits[px%2][py%4]
		grid[cy][cx].color = col
	}

	drawLine := func(x0, y0, x1, y1 int, col lipgloss.Color) {
		dx := absInt(x1 - x0)
		dy := absInt(y1 - y0)
		sx := -1
		if x0 < x1 {
			sx = 1
		}
		sy := -1
		if y0 < y1 {
			sy = 1
		}
		err := dx - dy
		for {
			setDot(x0, y0, col)
			if filled {
				for fy := y0 + 1; fy < pxH; fy += 2 {
					setDot(x0, fy, col)
				}
			}
			if x0 == x1 && y0 == y1 {
				break
			}
			e2 := 2 * err
			if e2 > -dy {
				err -= dy
				x0 += sx
			}
			if e2 < dx {
				err += dx
				y0 += sy
			}
		}
	}

	for _, s := range series {
		if len(s.values) == 0 {
			continue
		}
		pts := make([][2]int, len(s.values))
		for i, v := range s.values {
			x := 0
			if len(s.values) > 1 {
				x = int(math.Round(float64(i) * float64(pxW-1) / float64(len(s.values)-1)))
			}
			norm := (v - minV) / (maxV - minV)
			y := int(math.Round((1.0 - norm) * float64(pxH-1)))
			pts[i] = [2]int{x, y}
		}
		if len(pts) == 1 {
			setDot(pts[0][0], pts[0][1], s.color)
		} else {
			for i := 0; i < len(pts)-1; i++ {
				drawLine(pts[i][0], pts[i][1], pts[i+1][0], pts[i+1][1], s.color)
			}
		}
	}

	var lines []string
	lines = append(lines, renderChartLegend(series))

	for r := 0; r < plotRows; r++ {
		yLabel := strings.Repeat(" ", yAxisW)
		if r == 0 {
			yLabel = fmt.Sprintf("%*s", yAxisW, formatCompactNum(maxV))
		} else if r == plotRows-1 {
			yLabel = fmt.Sprintf("%*s", yAxisW, formatCompactNum(minV))
		}
		var rowBuf strings.Builder
		rowBuf.WriteString(StyleMuted.Render(yLabel + " │"))
		for c := 0; c < plotCols; c++ {
			cell := grid[r][c]
			if cell.mask == 0 {
				rowBuf.WriteByte(' ')
			} else {
				ch := string(rune(0x2800 + cell.mask))
				rowBuf.WriteString(lipgloss.NewStyle().Foreground(cell.color).Render(ch))
			}
		}
		lines = append(lines, rowBuf.String())
	}

	// X-axis
	xAxis := strings.Repeat(" ", yAxisW+1) + "└" + strings.Repeat("─", plotCols)
	lines = append(lines, StyleMuted.Render(xAxis))
	if len(labels) > 0 {
		first := labels[0]
		last := labels[len(labels)-1]
		gap := maxInt(1, plotCols-runewidth.StringWidth(first)-runewidth.StringWidth(last))
		if len(labels) == 1 {
			lines = append(lines, strings.Repeat(" ", yAxisW+2)+StyleMuted.Render(first))
		} else {
			lines = append(lines, strings.Repeat(" ", yAxisW+2)+StyleMuted.Render(first+strings.Repeat(" ", gap)+last))
		}
	}
	return strings.Join(lines, "\n")
}

func renderSparkline(node *parser.Node, width int) string {
	vals := extractSparkValues(node.Arg(0))
	label := node.ArgString(1, "")
	if len(vals) == 0 {
		return StyleMuted.Render("▁▂▃  Sparkline empty")
	}
	minV, maxV := vals[0], vals[0]
	for _, v := range vals {
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}
	blocks := []rune{'▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}
	var b strings.Builder
	for _, v := range vals {
		idx := 3
		if maxV > minV {
			idx = int(math.Round((v - minV) / (maxV - minV) * float64(len(blocks)-1)))
		}
		if idx < 0 {
			idx = 0
		}
		if idx >= len(blocks) {
			idx = len(blocks) - 1
		}
		b.WriteRune(blocks[idx])
	}
	spark := lipgloss.NewStyle().Foreground(ColorAccent).Render(b.String())
	meta := StyleMuted.Render(fmt.Sprintf(" %s..%s (now %s)", formatCompactNum(minV), formatCompactNum(maxV), formatCompactNum(vals[len(vals)-1])))
	if label != "" {
		return StyleSubtitle.Render(label+": ") + spark + meta
	}
	return spark + meta
}

func extractSparkValues(arg any) []float64 {
	arr, ok := arg.([]any)
	if !ok {
		return nil
	}
	out := make([]float64, len(arr))
	for i, v := range arr {
		out[i] = toFloat64(v)
	}
	return out
}

func renderPieChart(node *parser.Node, width int) string {
	type sliceEntry struct {
		label string
		val   float64
		color lipgloss.Color
	}
	var entries []sliceEntry

	// PieChart(labels, values) OR PieChart([Slice(label, value), ...])
	if arr0, ok := node.Arg(0).([]any); ok && len(arr0) > 0 {
		if firstNode, ok := arr0[0].(*parser.Node); ok && firstNode.Type == "Slice" {
			for idx, item := range arr0 {
				if sn, ok := item.(*parser.Node); ok && sn.Type == "Slice" {
					entries = append(entries, sliceEntry{
						label: sn.ArgString(0, fmt.Sprintf("Item %d", idx+1)),
						val:   math.Max(0, toFloat64(sn.Arg(1))),
						color: ChartPalette[idx%len(ChartPalette)],
					})
				}
			}
		} else {
			labels := extractLabels(node.Arg(0))
			vals := extractSparkValues(node.Arg(1))
			for idx, lbl := range labels {
				var v float64
				if idx < len(vals) {
					v = math.Max(0, vals[idx])
				}
				entries = append(entries, sliceEntry{
					label: lbl,
					val:   v,
					color: ChartPalette[idx%len(ChartPalette)],
				})
			}
		}
	}

	if len(entries) == 0 {
		return StyleMuted.Render("◔  Distribution chart awaiting data...")
	}
	total := 0.0
	for _, e := range entries {
		total += e.val
	}
	if total <= 0 {
		total = 1
	}

	barW := maxInt(16, minInt(48, width-4))
	var bar strings.Builder
	used := 0
	for i, e := range entries {
		seg := int(math.Round((e.val / total) * float64(barW)))
		if i == len(entries)-1 {
			seg = maxInt(0, barW-used)
		}
		if seg == 0 && e.val > 0 && used < barW {
			seg = 1
		}
		used += seg
		bar.WriteString(lipgloss.NewStyle().Foreground(e.color).Render(strings.Repeat("█", seg)))
	}

	var legend []string
	for _, e := range entries {
		pct := (e.val / total) * 100
		dot := lipgloss.NewStyle().Foreground(e.color).Render("●")
		legend = append(legend, fmt.Sprintf("%s %s %s (%s)",
			dot,
			StyleText.Render(e.label),
			StyleStatVal.Render(fmt.Sprintf("%.0f%%", pct)),
			StyleMuted.Render(formatCompactNum(e.val)),
		))
	}
	return bar.String() + "\n" + strings.Join(legend, "\n")
}

func renderChartLegend(series []chartSeries) string {
	var parts []string
	for _, s := range series {
		dot := lipgloss.NewStyle().Foreground(s.color).Render("●")
		parts = append(parts, dot+" "+StyleMuted.Render(s.name))
	}
	return strings.Join(parts, "   ")
}

func formatCompactNum(v float64) string {
	if v == math.Trunc(v) {
		return fmt.Sprintf("%d", int64(v))
	}
	return fmt.Sprintf("%.1f", v)
}

func absInt(a int) int {
	if a < 0 {
		return -a
	}
	return a
}
