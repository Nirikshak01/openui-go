package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/openui-hackathon/openui-go/pkg/sysinfo"
)

func buildDemoDashboard() string {
	s := sysinfo.Collect()

	memTrend := "up"
	memStatus := "healthy"
	if s.MemPct >= 90 {
		memTrend = "down"
		memStatus = "critical"
	} else if s.MemPct >= 75 {
		memTrend = "down"
		memStatus = "warning"
	}

	loadStatus := "healthy"
	if s.Load1 > float64(s.CPUs)*1.5 {
		loadStatus = "critical"
	} else if s.Load1 > float64(s.CPUs)*0.85 {
		loadStatus = "warning"
	}

	rootStatus := "healthy"
	if s.RootPct >= 90 {
		rootStatus = "critical"
	} else if s.RootPct >= 75 {
		rootStatus = "warning"
	}

	var rows []map[string]any
	rows = append(rows,
		map[string]any{
			"name":    "System RAM",
			"kind":    "Memory",
			"used":    fmt.Sprintf("%.2f GiB", s.MemUsedGB),
			"total":   fmt.Sprintf("%.2f GiB", s.MemTotalGB),
			"pct":     fmt.Sprintf("%.1f%%", s.MemPct),
			"numVal":  s.MemPct,
			"status":  memStatus,
			"summary": fmt.Sprintf("Used %.2f GiB of %.2f GiB total (%.2f GiB cache/buffers, %.2f GiB available).", s.MemUsedGB, s.MemTotalGB, s.MemCacheGB, s.MemAvailGB),
		},
		map[string]any{
			"name":    "Page Cache",
			"kind":    "Memory",
			"used":    fmt.Sprintf("%.2f GiB", s.MemCacheGB),
			"total":   fmt.Sprintf("%.2f GiB", s.MemTotalGB),
			"pct":     fmt.Sprintf("%.1f%%", safePct(s.MemCacheGB, s.MemTotalGB)),
			"numVal":  safePct(s.MemCacheGB, s.MemTotalGB),
			"status":  "healthy",
			"summary": fmt.Sprintf("Reclaimable Linux buffers + page cache: %.2f GiB.", s.MemCacheGB),
		},
		map[string]any{
			"name":    "Swap Space",
			"kind":    "Swap",
			"used":    fmt.Sprintf("%.2f GiB", s.SwapUsedGB),
			"total":   fmt.Sprintf("%.2f GiB", s.SwapTotalGB),
			"pct":     fmt.Sprintf("%.1f%%", s.SwapPct),
			"numVal":  s.SwapPct,
			"status":  swapHealth(s.SwapPct),
			"summary": fmt.Sprintf("Swap utilization %.1f%% (%.2f / %.2f GiB).", s.SwapPct, s.SwapUsedGB, s.SwapTotalGB),
		},
	)
	for _, m := range s.Mounts {
		rows = append(rows, map[string]any{
			"name":    "Disk " + m.Mount,
			"kind":    "Storage",
			"used":    fmt.Sprintf("%.1f GiB", m.UsedGB),
			"total":   fmt.Sprintf("%.1f GiB", m.TotalGB),
			"pct":     fmt.Sprintf("%.1f%%", m.UsedPct),
			"numVal":  m.UsedPct,
			"status":  m.Status,
			"summary": fmt.Sprintf("Mount %s: %.1f GiB free out of %.1f GiB (%.1f%% used).", m.Mount, m.FreeGB, m.TotalGB, m.UsedPct),
		})
	}
	rows = append(rows, map[string]any{
		"name":    "CPU Load Avg",
		"kind":    "Compute",
		"used":    fmt.Sprintf("%.2f (1m)", s.Load1),
		"total":   fmt.Sprintf("%d cores", s.CPUs),
		"pct":     fmt.Sprintf("%.1f%%", safePct(s.Load1, float64(s.CPUs))),
		"numVal":  safePct(s.Load1, float64(s.CPUs)),
		"status":  loadStatus,
		"summary": fmt.Sprintf("Host %s (%s %s) load avg: %.2f / %.2f / %.2f across %d CPUs.", s.Hostname, s.Distro, s.Arch, s.Load1, s.Load5, s.Load15, s.CPUs),
	})

	rowsJSON, _ := json.Marshal(rows)
	hostQ, _ := json.Marshal(fmt.Sprintf("Live Host Telemetry • %s (%s • %s)", s.Hostname, s.Distro, s.Kernel))
	memValQ, _ := json.Marshal(fmt.Sprintf("%.2f / %.2f GiB", s.MemUsedGB, s.MemTotalGB))
	memDeltaQ, _ := json.Marshal(fmt.Sprintf("%.1f%% used", s.MemPct))
	diskValQ, _ := json.Marshal(fmt.Sprintf("%.1f / %.1f GiB", s.RootUsedGB, s.RootTotGB))
	diskDeltaQ, _ := json.Marshal(fmt.Sprintf("%.1f%% used", s.RootPct))
	loadValQ, _ := json.Marshal(fmt.Sprintf("%.2f", s.Load1))
	loadDeltaQ, _ := json.Marshal(fmt.Sprintf("%d cores", s.CPUs))
	upValQ, _ := json.Marshal(s.Uptime)
	archQ, _ := json.Marshal(s.Arch)
	reportQ, _ := json.Marshal(fmt.Sprintf("host=%s os=%s kernel=%s ram=%.2f/%.2fGiB(%.1f%%) disk=%.1f/%.1fGiB(%.1f%%) load=%.2f",
		s.Hostname, s.Distro, s.Kernel, s.MemUsedGB, s.MemTotalGB, s.MemPct, s.RootUsedGB, s.RootTotGB, s.RootPct, s.Load1))

	return fmt.Sprintf(`root = Card([hdr, kpis, bars, controls, status_chips, tabs, actions])
hdr = CardHeader("openui-go — System, RAM, Storage & Diagnostics", %s)
$filter = ""
$status = "All"
$profile = "balanced"
$strict = true
$threshold = 80
$pins = 0
resources = %s
byStatus = $status == "All" ? resources : @Filter(resources, "status", "==", $status)
filtered = @Filter(byStatus, "name", "contains", $filter)
kpis = Grid([stat_mem, stat_disk, stat_cpu, stat_up], 4)
stat_mem = Stat("System RAM", %s, %s, %q)
stat_disk = Stat("Root Storage", %s, %s, %q)
stat_cpu = Stat("CPU Load (1m)", %s, %s, "neutral")
stat_up = Stat("Uptime", %s, %s, "up")
bars = Grid([Progress("RAM Utilization", %.1f, 100), Progress("Root Disk Utilization", %.1f, 100)], 2)
controls = Stack([filter_in, prof_sel, strict_chk], "row", "m")
filter_in = Input("filter", "Filter resource (e.g. RAM, Disk, CPU)...", "text", null, $filter)
prof_sel = Select("profile", [SelectItem("balanced", "Balanced"), SelectItem("performance", "Performance"), SelectItem("powersave", "Power Save")], "Profile", null, $profile)
strict_chk = Checkbox("strict", "Strict Alerts", true, $strict)
status_chips = Chips("status", "single", [ChipItem("All", "All"), ChipItem("healthy", "Healthy"), ChipItem("warning", "Warning"), ChipItem("critical", "Critical")], null, $status)
tabs = Tabs([TabItem("storage", "RAM & Storage", [storage_panel]), TabItem("charts", "Telemetry Charts", [charts_panel]), TabItem("diag", "System Diagnostics", [diag_panel])])
storage_panel = @Count(filtered) > 0 ? Table([Col("Resource", filtered.name), Col("Type", filtered.kind), Col("Used", filtered.used), Col("Total", filtered.total), Col("Usage", filtered.pct, "number"), Col("Health", @Each(filtered, "r", Badge(r.status, r.status == "healthy" ? "success" : r.status == "warning" ? "warning" : "danger")))]) : Callout("warning", "No Matching Subsystems", "Clear or adjust the filter above.")
charts_panel = Stack([mem_bar, load_line, cpu_spark, mem_pie], "column", "m")
mem_bar = BarChart(["Used RAM", "Page Cache", "Available", "Swap Used"], [Series("GiB", [%.2f, %.2f, %.2f, %.2f])])
load_line = LineChart(["15m ago", "5m ago", "Now"], [Series("Load Avg", [%.2f, %.2f, %.2f])])
cpu_spark = Sparkline([%.2f, %.2f, %.2f, %.2f, %.2f], "Host Load Trend")
mem_pie = PieChart(["Active RAM", "Page Cache", "Free RAM"], [%.2f, %.2f, %.2f])
diag_panel = Stack([diag_cards, thresh_slider, diag_acc], "column", "m")
diag_cards = @Count(filtered) > 0 ? Grid(@Each(filtered, "r", Card([Text(r.name, "large-heavy"), Badge(r.used + " / " + r.total + " (" + r.pct + ")", r.status == "healthy" ? "success" : r.status == "warning" ? "warning" : "danger"), Text(r.summary, "small"), Buttons([Button("Inspect", @OpenModal(r.name, r)), Button("+ Pin", @Increment($pins, 1), "secondary")], "row")])), 2) : Callout("info", "No Cards", "Filter cleared nothing.")
thresh_slider = Slider("threshold", "continuous", 50, 95, 5, [80], "Alert Threshold (%%)", null, $threshold)
diag_acc = Accordion([AccordionItem("sys", "Host & Kernel Summary", [Text("Hostname: " + %q + " | OS: " + %q + " | Kernel: " + %q + " | Alert Threshold: " + $threshold + "%% | Pinned: " + $pins)]), AccordionItem("tui", "openui-go Architecture", [Text("Streaming OpenUI Lang 1.0 parser + Kitty U+10EEEE HD images + TrueColor half-blocks + 18 zero-key scrapers.")])])
actions = Buttons([btn_refresh, btn_diag, btn_form, btn_copy, btn_reset], "row")
btn_refresh = Button("Refresh Telemetry", @ToAssistant("Refresh live system metrics", { scene: "dashboard" }))
btn_diag = Button("Run Diagnostics", @ToAssistant("Run diagnostics report", { scene: "diagnostics", host: %q, memPct: %.1f, rootPct: %.1f }), "secondary")
btn_form = Button("Alert Config Form", @ToAssistant("Open alert threshold form", { scene: "form" }), "secondary")
btn_copy = Button("Copy Report", @CopyToClipboard(%s), "secondary")
btn_reset = Button("Reset Filter", Action([@Reset($filter, $status, $profile, $threshold, $pins), @Set($strict, true)]), "tertiary")
`,
		string(hostQ),
		string(rowsJSON),
		string(memValQ), string(memDeltaQ), memTrend,
		string(diskValQ), string(diskDeltaQ), healthToTrend(rootStatus),
		string(loadValQ), string(loadDeltaQ),
		string(upValQ), string(archQ),
		s.MemPct, s.RootPct,
		s.MemUsedGB, s.MemCacheGB, s.MemAvailGB, s.SwapUsedGB,
		s.Load15, s.Load5, s.Load1,
		s.Load15, (s.Load15+s.Load5)/2, s.Load5, (s.Load5+s.Load1)/2, s.Load1,
		maxFloat(0.01, s.MemUsedGB-s.MemCacheGB), s.MemCacheGB, s.MemAvailGB,
		s.Hostname, s.Distro, s.Kernel,
		s.Hostname, s.MemPct, s.RootPct,
		string(reportQ),
	)
}

func safePct(part, total float64) float64 {
	if total <= 0 {
		return 0
	}
	v := (part / total) * 100
	if v > 100 {
		return 100
	}
	if v < 0 {
		return 0
	}
	return float64(int(v*10+0.5)) / 10.0
}

func swapHealth(pct float64) string {
	if pct >= 80 {
		return "critical"
	}
	if pct >= 50 {
		return "warning"
	}
	return "healthy"
}

func healthToTrend(status string) string {
	if status == "healthy" {
		return "up"
	}
	return "down"
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func buildDiagnosticsScene() string {
	s := sysinfo.Collect()
	overall := "success"
	headline := "All System Diagnostics Passed"
	if s.MemPct >= 90 || s.RootPct >= 90 {
		overall = "warning"
		headline = "Elevated Resource Utilization Detected"
	}
	desc, _ := json.Marshal(fmt.Sprintf("Host %s (%s, %s): RAM %.2f/%.2f GiB (%.1f%%), Root Disk %.1f/%.1f GiB (%.1f%%), Load %.2f / %d cores.",
		s.Hostname, s.Distro, s.Kernel, s.MemUsedGB, s.MemTotalGB, s.MemPct, s.RootUsedGB, s.RootTotGB, s.RootPct, s.Load1, s.CPUs))
	return fmt.Sprintf(`root = Card([hdr, callout, list, div1, actions])
hdr = CardHeader("System Diagnostics Report", "Live Linux /proc + statfs + OpenUI Subsystem Audit")
callout = Callout(%q, %q, %s)
list = ListBlock([item1, item2, item3, item4], "number")
item1 = ListItem("Memory & Swap Check", %q)
item2 = ListItem("Storage Mount Check", %q)
item3 = ListItem("CPU & Load Average", %q)
item4 = ListItem("OpenUI Renderer & Kitty Graphics", "Incremental parser, Braille charts, and Kitty U+10EEEE / TrueColor pipeline active", null, "Configure Alerts", @ToAssistant("Open alert config form", { scene: "form" }))
div1 = Divider("Next")
actions = Buttons([Button("Back to System Dashboard", @ToAssistant("Return to dashboard", { scene: "dashboard" })), Button("Alert Config Form", @ToAssistant("Open alert config form", { scene: "form" }), "secondary")], "row")
`,
		overall, headline, string(desc),
		fmt.Sprintf("RAM %.2f / %.2f GiB (%.1f%%) | Available %.2f GiB | Swap %.2f / %.2f GiB", s.MemUsedGB, s.MemTotalGB, s.MemPct, s.MemAvailGB, s.SwapUsedGB, s.SwapTotalGB),
		fmt.Sprintf("Root / %.1f / %.1f GiB (%.1f%% used)", s.RootUsedGB, s.RootTotGB, s.RootPct),
		fmt.Sprintf("1m: %.2f | 5m: %.2f | 15m: %.2f across %d CPU cores", s.Load1, s.Load5, s.Load15, s.CPUs),
	)
}

const demoForm = `root = Card([hdr, form])
hdr = CardHeader("System Alert Rule Configuration", "Test Form Validation + @ToAssistant Submission")
$service = "node-exporter"
$owner_email = ""
$target = "edge"
$confirm = true
form = Form("alert_config", Buttons([submit_btn, back_btn], "row"), [f_service, f_email, f_target, f_confirm])
f_service = FormControl("Host / Service Name", Input("service", "e.g. node-exporter", "text", { required: true, minLength: 3 }, $service), "Required, min 3 chars")
f_email = FormControl("On-Call Email", Input("email", "ops@company.dev", "email", { required: true, email: true }, $owner_email), "Validated before submit")
f_target = FormControl("Alert Channel", Select("target", [SelectItem("edge", "PagerDuty"), SelectItem("us-east", "Slack #ops"), SelectItem("eu-west", "Webhook")], "Choose channel", null, $target))
f_confirm = FormControl("Auto-Remediation", Checkbox("confirm", "Enable automated threshold alerts", true, $confirm))
submit_btn = Button("Save Alert Rule", @ToAssistant("Save alert configuration", { scene: "deployed" }))
back_btn = Button("Back to Dashboard", @ToAssistant("Return to dashboard", { scene: "dashboard" }), "secondary")
`

func demoProgramForAction(ctxData any, formState map[string]any) string {
	if m, ok := ctxData.(map[string]any); ok {
		switch strings.TrimSpace(fmt.Sprint(m["scene"])) {
		case "diagnostics":
			return buildDiagnosticsScene()
		case "form":
			return demoForm
		case "deployed":
			svc := "node-exporter"
			email := "ops@company.dev"
			target := "edge"
			if dc, ok := formState["alert_config"].(map[string]any); ok {
				if f, ok := dc["service"].(map[string]any); ok && f["value"] != nil {
					svc = fmt.Sprint(f["value"])
				}
				if f, ok := dc["email"].(map[string]any); ok && f["value"] != nil {
					email = fmt.Sprint(f["value"])
				}
				if f, ok := dc["target"].(map[string]any); ok && f["value"] != nil {
					target = fmt.Sprint(f["value"])
				}
			}
			payload, _ := json.MarshalIndent(map[string]any{
				"context":   ctxData,
				"formState": formState,
			}, "", "  ")
			svcQ, _ := json.Marshal(svc)
			emailQ, _ := json.Marshal(email)
			targetQ, _ := json.Marshal(target)
			payloadQ, _ := json.Marshal(string(payload))
			return fmt.Sprintf(`root = Card([hdr, callout, kpis, code, actions])
hdr = CardHeader("Alert Rule Saved", "Form state received via OpenUI ActionEvent")
callout = Callout("success", %s, %s)
kpis = Grid([Stat("Target", %s, "armed", "up"), Stat("Channel", %s, "active", "neutral")], 2)
code = CodeBlock("json", %s)
actions = Buttons([Button("Back to System Dashboard", @ToAssistant("Back to dashboard", { scene: "dashboard" }))], "row")
`,
				`"Armed rule for " + `+string(svcQ),
				`"Notifications routed to " + `+string(emailQ)+` + " via " + `+string(targetQ),
				string(svcQ),
				string(targetQ),
				string(payloadQ),
			)
		}
	}
	return buildDemoDashboard()
}
