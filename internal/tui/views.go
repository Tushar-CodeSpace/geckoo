package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Tushar-CodeSpace/geckoo/internal/alert"
	"github.com/Tushar-CodeSpace/geckoo/internal/collector"
	"github.com/Tushar-CodeSpace/geckoo/internal/storage"

	"github.com/Tushar-CodeSpace/rtx"
	"github.com/Tushar-CodeSpace/rtx/term"
	"github.com/Tushar-CodeSpace/rtx/ui"
)

type fleetMatrixProps struct {
	Results    []collector.CheckResult
	Selected   int
	Sort       sortMode
	Uptimes    map[string]float64
	History    map[string][]storage.CheckLog
	OnSelect   func(int)
	OnInspect  func(int)
	OnCycleSort func()
}

func fleetMatrixView(c *rtx.C, p fleetMatrixProps) rtx.Node {
	theme := rtx.UseContext(c, themeCtx)

	hdr := fmt.Sprintf("  %-14s %-6s %-8s %-8s %-7s %-12s %-8s %-6s %-7s %s",
		"TARGET", "PROTO", "STATUS", "LATENCY", "UP24H", "TREND", "LOAD/RAM", "DISK", "TEMP", "SUMMARY")

	var rows []rtx.Node
	rows = append(rows,
		rtx.Box(rtx.BoxProps{Direction: rtx.Row, Width: rtx.Percent(100), Justify: rtx.JustifySpaceBetween, Align: rtx.AlignCenter},
			rtx.Text("FLEET TELEMETRY MATRIX — REAL-TIME MULTI-HOST COMPARISON").Bold().Fg(theme.Accent).NoWrap(),
			rtx.Box(rtx.BoxProps{Direction: rtx.Row, Gap: 1},
				ui.Badge("SORT:"+p.Sort.Label(), theme.Primary, rtx.Black),
				rtx.Text("[s] sort • [i] inspect • [e] issues").Fg(theme.Dim).NoWrap(),
			),
		),
		rtx.Box(rtx.BoxProps{Height: rtx.Cells(1)}),
		rtx.Text(hdr).Bold().Fg(theme.Accent).Truncate(),
	)

	if len(p.Results) == 0 {
		rows = append(rows, rtx.Text("  No targets match current filter criteria.").Fg(theme.Dim).NoWrap())
	} else {
		for i, r := range p.Results {
			idx := i
			selected := i == p.Selected
			upStr := "  --  "
			if up, ok := p.Uptimes[r.TargetName]; ok {
				upStr = fmt.Sprintf("%5.1f%%", up)
			}
			spark := latencySamples(p.History[r.TargetName], 10)
			if len(spark) == 0 {
				spark = []float64{r.LatencyMs}
			}

			loadRam := "--"
			if ram, ok := r.Metrics["mem_used_pct"]; ok {
				loadRam = fmt.Sprintf("R:%.0f%%", ram)
				if ld, ok2 := r.Metrics["load_1m"]; ok2 {
					loadRam = fmt.Sprintf("%.1f/%.0f%%", ld, ram)
				}
			}
			diskStr := "--"
			if dk, ok := r.Metrics["disk_used_pct"]; ok {
				diskStr = fmt.Sprintf("%.0f%%", dk)
			}
			tempStr := "--"
			if tc, ok := r.Metrics["temp_c"]; ok {
				tempStr = fmt.Sprintf("%.1f°C", tc)
			}

			glyph := statusGlyph(r.Status)
			bg := rtx.DefaultColor
			if selected {
				glyph = "▸"
				bg = theme.RowHi
			}

			rows = append(rows, rtx.ElKey(r.TargetName, matrixRowComp, matrixRowProps{
				Result:   r,
				Glyph:    glyph,
				Selected: selected,
				Bg:       bg,
				Uptime:   upStr,
				Spark:    spark,
				LoadRam:  loadRam,
				Disk:     diskStr,
				Temp:     tempStr,
				OnClick: func() {
					if p.OnSelect != nil {
						p.OnSelect(idx)
					}
				},
			}))
		}
	}

	return rtx.Box(rtx.BoxProps{
		Direction:   rtx.Column,
		Width:       rtx.Percent(100),
		Height:      rtx.Percent(100),
		Border:      rtx.BorderRounded,
		BorderColor: theme.BorderAct,
		BorderTitle: fmt.Sprintf("[F2] FLEET MATRIX (%d HOSTS)", len(p.Results)),
		Bg:          theme.CardBg,
		Padding:     rtx.PadXY(1, 0),
		Overflow:    rtx.OverflowClip,
	}, rows...)
}

type matrixRowProps struct {
	Result   collector.CheckResult
	Glyph    string
	Selected bool
	Bg       rtx.Color
	Uptime   string
	Spark    []float64
	LoadRam  string
	Disk     string
	Temp     string
	OnClick  func()
}

func matrixRowComp(c *rtx.C, p matrixRowProps) rtx.Node {
	theme := rtx.UseContext(c, themeCtx)
	rtx.UseMouse(c, func(ev term.MouseEvent) {
		if ev.Action == term.MousePress && ev.Button == term.MouseLeft && p.OnClick != nil {
			p.OnClick()
		}
	})

	r := p.Result
	lat := fmt.Sprintf("%6.1fms", r.LatencyMs)
	summary := r.Summary
	if r.Error != "" {
		summary = "ERR: " + r.Error
	}

	return rtx.Box(rtx.BoxProps{
		Direction: rtx.Row,
		Width:     rtx.Percent(100),
		Height:    rtx.Cells(1),
		Bg:        p.Bg,
		Align:     rtx.AlignCenter,
	},
		rtx.Text(p.Glyph+" ").Bold().Fg(statusColor(theme, r.Status)).NoWrap(),
		rtx.Textf("%-14s ", truncate(r.TargetName, 14)).Bold().Fg(theme.Text).NoWrap(),
		rtx.Textf("%-6s ", truncate(strings.ToLower(r.TargetType), 6)).Fg(theme.Muted).NoWrap(),
		rtx.Textf("%-8s ", statusLabel(r.Status)).Bold().Fg(statusColor(theme, r.Status)).NoWrap(),
		rtx.Textf("%-8s ", lat).Fg(latencyColor(theme, r.LatencyMs)).NoWrap(),
		rtx.Textf("%-7s ", p.Uptime).Fg(theme.Primary).NoWrap(),
		rtx.Box(rtx.BoxProps{Width: rtx.Cells(12), FlexShrink: rtx.FloatPtr(0)}, ui.Sparkline(p.Spark, theme.Accent)),
		rtx.Textf("%-8s ", truncate(p.LoadRam, 8)).Fg(theme.Text).NoWrap(),
		rtx.Textf("%-6s ", truncate(p.Disk, 6)).Fg(theme.Muted).NoWrap(),
		rtx.Textf("%-7s ", truncate(p.Temp, 7)).Fg(tempTextColor(theme, r)).NoWrap(),
		rtx.Box(rtx.BoxProps{FlexGrow: 1}, rtx.Text(summary).Fg(theme.Muted).Truncate()),
	)
}

type alertCenterProps struct {
	Alerts []storage.AlertRecord
	Scroll int
}

func alertCenterView(c *rtx.C, p alertCenterProps) rtx.Node {
	theme := rtx.UseContext(c, themeCtx)

	crit, warn, rec, delivered := 0, 0, 0, 0
	byTarget := make(map[string]int)
	for _, al := range p.Alerts {
		byTarget[al.TargetName]++
		if al.Delivered {
			delivered++
		}
		switch al.Severity {
		case string(alert.SeverityCritical):
			crit++
		case string(alert.SeverityWarning):
			warn++
		case string(alert.SeverityRecovery):
			rec++
		}
	}

	kpiCard := func(title string, count int, col rtx.Color) rtx.Node {
		return rtx.Box(rtx.BoxProps{
			Direction:   rtx.Column,
			FlexGrow:    1,
			Height:      rtx.Cells(4),
			Border:      rtx.BorderRounded,
			BorderColor: col,
			Bg:          theme.CardBg,
			Padding:     rtx.PadXY(1, 0),
			Justify:     rtx.JustifyCenter,
		},
			rtx.Text(title).Fg(theme.Muted).NoWrap(),
			rtx.Textf("%d", count).Bold().Fg(col).NoWrap(),
		)
	}

	var rows []rtx.Node
	rows = append(rows, rtx.Textf("  %-19s %-14s %-10s %-14s %-10s %s",
		"TIMESTAMP (UTC)", "TARGET", "SEVERITY", "RULE", "WEBHOOK", "MESSAGE").Bold().Fg(theme.Accent).Truncate())

	if len(p.Alerts) == 0 {
		rows = append(rows, rtx.Text("  No alert events recorded — all thresholds are within SLA.").Fg(theme.Up).NoWrap())
	} else {
		start := min(p.Scroll, max(0, len(p.Alerts)-1))
		for _, al := range p.Alerts[start:] {
			sev := strings.ToUpper(al.Severity)
			col := theme.Up
			if al.Severity == string(alert.SeverityCritical) {
				col = theme.Down
			} else if al.Severity == string(alert.SeverityWarning) {
				col = theme.Warn
			}
			deliv := "LOCAL"
			if al.Delivered {
				deliv = "SENT"
			}
			rows = append(rows, rtx.Box(rtx.BoxProps{Direction: rtx.Row, Width: rtx.Percent(100), Height: rtx.Cells(1)},
				rtx.Textf("  %-19s ", al.Timestamp.UTC().Format("2006-01-02 15:04:05")).Fg(theme.Dim).NoWrap(),
				rtx.Textf("%-14s ", truncate(al.TargetName, 14)).Bold().Fg(theme.Text).NoWrap(),
				rtx.Textf("%-10s ", sev).Bold().Fg(col).NoWrap(),
				rtx.Textf("%-14s ", truncate(al.Rule, 14)).Fg(theme.Accent).NoWrap(),
				rtx.Textf("%-10s ", deliv).Fg(theme.Muted).NoWrap(),
				rtx.Box(rtx.BoxProps{FlexGrow: 1}, rtx.Text(al.Message).Fg(theme.Muted).Truncate()),
			))
		}
	}

	return rtx.Box(rtx.BoxProps{Direction: rtx.Column, Width: rtx.Percent(100), Height: rtx.Percent(100), Gap: 1},
		rtx.Box(rtx.BoxProps{Direction: rtx.Row, Width: rtx.Percent(100), Height: rtx.Cells(4), Gap: 1, FlexShrink: rtx.FloatPtr(0)},
			kpiCard("CRITICAL ALERTS", crit, theme.Down),
			kpiCard("WARNINGS", warn, theme.Warn),
			kpiCard("RECOVERIES", rec, theme.Up),
			kpiCard("WEBHOOKS SENT", delivered, theme.Accent),
		),
		rtx.Box(rtx.BoxProps{
			Direction:   rtx.Column,
			Width:       rtx.Percent(100),
			FlexGrow:    1,
			Border:      rtx.BorderRounded,
			BorderColor: theme.BorderAct,
			BorderTitle: fmt.Sprintf("[F3] ALERT INCIDENT LOG (%d EVENTS • ↑/↓ SCROLL)", len(p.Alerts)),
			Bg:          theme.CardBg,
			Padding:     rtx.PadXY(1, 0),
			Overflow:    rtx.OverflowClip,
		}, rows...),
	)
}

type topologyViewProps struct {
	Results []collector.CheckResult
	OnPick  func(targetName string)
}

func topologyView(c *rtx.C, p topologyViewProps) rtx.Node {
	theme := rtx.UseContext(c, themeCtx)

	grouped := make(map[string][]collector.CheckResult)
	for _, r := range p.Results {
		proto := strings.ToUpper(r.TargetType)
		if proto == "" {
			proto = "OTHER"
		}
		grouped[proto] = append(grouped[proto], r)
	}
	protos := make([]string, 0, len(grouped))
	for k := range grouped {
		protos = append(protos, k)
	}
	sort.Strings(protos)

	if len(protos) == 0 {
		return rtx.Box(rtx.BoxProps{
			Width:       rtx.Percent(100),
			Height:      rtx.Percent(100),
			Border:      rtx.BorderRounded,
			BorderColor: theme.BorderAct,
			BorderTitle: "[F4] PROTOCOL TOPOLOGY",
			Bg:          theme.CardBg,
			Align:       rtx.AlignCenter,
			Justify:     rtx.JustifyCenter,
		}, rtx.Text("No targets available for protocol topology.").Fg(theme.Dim))
	}

	var cards []rtx.Node
	for _, proto := range protos {
		items := grouped[proto]
		upCount := 0
		sumLat := 0.0
		for _, it := range items {
			if it.Status == collector.StatusUp {
				upCount++
			}
			sumLat += it.LatencyMs
		}
		sla := float64(upCount) / float64(len(items))
		avgLat := sumLat / float64(len(items))
		barCol := theme.Up
		if sla < 1.0 && sla >= 0.5 {
			barCol = theme.Warn
		} else if sla < 0.5 {
			barCol = theme.Down
		}

		var hostNodes []rtx.Node
		for _, it := range items {
			name := it.TargetName
			hostNodes = append(hostNodes, rtx.ElKey(name, topologyHostRow, topologyHostProps{
				Result:  it,
				OnClick: func() {
					if p.OnPick != nil {
						p.OnPick(name)
					}
				},
			}))
		}

		cards = append(cards, rtx.Box(rtx.BoxProps{
			Direction:   rtx.Column,
			FlexGrow:    1,
			MinWidth:    28,
			Height:      rtx.Percent(100),
			Border:      rtx.BorderRounded,
			BorderColor: theme.BorderDim,
			BorderTitle: fmt.Sprintf(" %s (%d/%d UP) ", proto, upCount, len(items)),
			Bg:          theme.CardBg,
			Padding:     rtx.PadAll(1),
			Gap:         1,
			Overflow:    rtx.OverflowClip,
		},
			ui.ProgressBar(ui.ProgressBarProps{
				Label:   "SLA",
				Value:   sla,
				Width:   12,
				Color:   barCol,
				TrackFg: theme.BorderDim,
			}),
			rtx.Textf("Avg Latency: %.1fms", avgLat).Fg(theme.Accent).NoWrap(),
			rtx.Divider(theme.BorderDim),
			rtx.Box(rtx.BoxProps{Direction: rtx.Column, Width: rtx.Percent(100)}, hostNodes...),
		))
	}

	return rtx.Box(rtx.BoxProps{
		Direction: rtx.Row,
		Width:     rtx.Percent(100),
		Height:    rtx.Percent(100),
		Gap:       1,
	}, cards...)
}

type topologyHostProps struct {
	Result  collector.CheckResult
	OnClick func()
}

func topologyHostRow(c *rtx.C, p topologyHostProps) rtx.Node {
	theme := rtx.UseContext(c, themeCtx)
	rtx.UseMouse(c, func(ev term.MouseEvent) {
		if ev.Action == term.MousePress && ev.Button == term.MouseLeft && p.OnClick != nil {
			p.OnClick()
		}
	})
	return rtx.Box(rtx.BoxProps{
		Direction: rtx.Row,
		Width:     rtx.Percent(100),
		Height:    rtx.Cells(1),
		Justify:   rtx.JustifySpaceBetween,
	},
		rtx.Box(rtx.BoxProps{Direction: rtx.Row},
			rtx.Text(statusGlyph(p.Result.Status)+" ").Bold().Fg(statusColor(theme, p.Result.Status)).NoWrap(),
			rtx.Text(truncate(p.Result.TargetName, 16)).Fg(theme.Text).NoWrap(),
		),
		rtx.Textf("%.1fms", p.Result.LatencyMs).Fg(latencyColor(theme, p.Result.LatencyMs)).NoWrap(),
	)
}

type paletteCommand struct {
	ID    string
	Label string
	Hint  string
	Run   func()
}

type commandPaletteProps struct {
	Open     bool
	Query    string
	Selected int
	Commands []paletteCommand
	OnClose  func()
}

func filterPaletteCommands(cmds []paletteCommand, q string) []paletteCommand {
	needle := strings.ToLower(strings.TrimSpace(q))
	if needle == "" {
		return cmds
	}
	var out []paletteCommand
	for _, cmd := range cmds {
		hay := strings.ToLower(cmd.ID + " " + cmd.Label + " " + cmd.Hint)
		if strings.Contains(hay, needle) {
			out = append(out, cmd)
		}
	}
	return out
}

func commandPaletteModal(c *rtx.C, p commandPaletteProps) rtx.Node {
	theme := rtx.UseContext(c, themeCtx)
	if !p.Open {
		return nil
	}
	matches := filterPaletteCommands(p.Commands, p.Query)

	var itemNodes []rtx.Node
	if len(matches) == 0 {
		itemNodes = append(itemNodes, rtx.Text("  No matching commands.").Fg(theme.Dim).NoWrap())
	} else {
		limit := min(9, len(matches))
		for i := 0; i < limit; i++ {
			cmd := matches[i]
			selected := i == p.Selected
			bg := rtx.DefaultColor
			prefix := "  "
			fg := theme.Text
			if selected {
				bg = theme.RowHi
				prefix = "▸ "
				fg = theme.Accent
			}
			itemNodes = append(itemNodes, rtx.Box(rtx.BoxProps{
				Direction: rtx.Row,
				Width:     rtx.Percent(100),
				Height:    rtx.Cells(1),
				Bg:        bg,
				Justify:   rtx.JustifySpaceBetween,
			},
				rtx.Text(prefix+cmd.Label).Bold().Fg(fg).NoWrap(),
				rtx.Text(cmd.Hint).Fg(theme.Dim).NoWrap(),
			))
		}
	}

	return rtx.Portal(200,
		rtx.Box(rtx.BoxProps{
			Position:    rtx.PositionAbsolute,
			Width:       rtx.Cells(64),
			Height:      rtx.Cells(16),
			Border:      rtx.BorderRounded,
			BorderColor: theme.Accent,
			BorderTitle: "⚡ COMMAND PALETTE",
			Bg:          theme.HeaderBg,
			Padding:     rtx.PadAll(1),
			Gap:         1,
		},
			rtx.Box(rtx.BoxProps{
				Direction:   rtx.Row,
				Width:       rtx.Percent(100),
				Height:      rtx.Cells(3),
				Border:      rtx.BorderRounded,
				BorderColor: theme.Primary,
				Padding:     rtx.PadXY(1, 0),
				Align:       rtx.AlignCenter,
			},
				rtx.Text("> ").Bold().Fg(theme.Accent).NoWrap(),
				rtx.Text(p.Query).Fg(theme.Text).NoWrap(),
				rtx.Text("█").Fg(theme.Accent).NoWrap(),
			),
			rtx.Box(rtx.BoxProps{Direction: rtx.Column, Width: rtx.Percent(100), FlexGrow: 1}, itemNodes...),
			rtx.Text("↑/↓ select • Enter run • Esc close").Fg(theme.Dim).NoWrap(),
		),
	)
}

func sortedCheckResults(results []collector.CheckResult, mode sortMode, uptimes map[string]float64) []collector.CheckResult {
	if mode == sortDefault || len(results) <= 1 {
		return results
	}
	out := append([]collector.CheckResult(nil), results...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch mode {
		case sortSeverity:
			ra, rb := statusRank(a.Status), statusRank(b.Status)
			if ra != rb {
				return ra < rb
			}
			return a.LatencyMs > b.LatencyMs
		case sortLatency:
			return a.LatencyMs > b.LatencyMs
		case sortName:
			return strings.ToLower(a.TargetName) < strings.ToLower(b.TargetName)
		case sortUptime:
			ua, oka := uptimes[a.TargetName]
			ub, okb := uptimes[b.TargetName]
			if !oka {
				ua = 101
			}
			if !okb {
				ub = 101
			}
			if ua != ub {
				return ua < ub
			}
			return a.TargetName < b.TargetName
		default:
			return false
		}
	})
	return out
}

func statusRank(s collector.Status) int {
	switch s {
	case collector.StatusDown:
		return 0
	case collector.StatusWarn:
		return 1
	default:
		return 2
	}
}

func percentileLatency(results []collector.CheckResult) (p50, p95, maxL float64) {
	if len(results) == 0 {
		return 0, 0, 0
	}
	vals := make([]float64, len(results))
	for i, r := range results {
		vals[i] = r.LatencyMs
		if r.LatencyMs > maxL {
			maxL = r.LatencyMs
		}
	}
	sort.Float64s(vals)
	p50 = vals[(len(vals)-1)*50/100]
	p95 = vals[(len(vals)-1)*95/100]
	return p50, p95, maxL
}

func buildStreamJSONFrame(ev collector.CheckResult) streamJSONFrame {
	return streamJSONFrame{
		Timestamp: ev.Timestamp.UTC().Format("15:04:05Z"),
		Target:    ev.TargetName,
		Proto:     strings.ToLower(ev.TargetType),
		Status:    statusLabel(ev.Status),
		LatencyMs: ev.LatencyMs,
		Endpoint:  ev.Endpoint,
		Summary:   ev.Summary,
		Error:     ev.Error,
		Metrics:   ev.Metrics,
	}
}

func executePollCycle(ctx context.Context, runner *collector.Runner, alertEng *alert.Engine, store *storage.Store, seedHistory bool) pollResult {
	var seeded []collector.CheckResult
	if seedHistory && store != nil {
		if prev, err := store.RecentChecks(ctx, "", 60); err == nil {
			for i := len(prev) - 1; i >= 0; i-- {
				seeded = append(seeded, collector.CheckResult{
					Timestamp:  prev[i].Timestamp,
					TargetName: prev[i].TargetName,
					TargetType: prev[i].TargetType,
					Endpoint:   prev[i].Endpoint,
					Status:     prev[i].Status,
					LatencyMs:  prev[i].LatencyMs,
					Summary:    prev[i].Summary,
					Error:      prev[i].Error,
					Metrics:    prev[i].Metrics,
					Details:    prev[i].Details,
				})
			}
		}
	}

	results := runner.RunAll(ctx)
	var fired []alert.Event
	if alertEng != nil {
		fired = alertEng.Evaluate(ctx, results)
	}

	if store != nil {
		_ = store.SaveResults(ctx, results)
		for _, evt := range fired {
			_ = store.SaveAlert(ctx, storage.AlertRecord{
				Timestamp:  evt.Timestamp,
				TargetName: evt.TargetName,
				Severity:   string(evt.Severity),
				Rule:       evt.Rule,
				Message:    evt.Message,
				Delivered:  evt.Delivered,
			})
		}
	}

	uptimes := make(map[string]float64, len(results))
	history := make(map[string][]storage.CheckLog, len(results))
	var recentAlerts []storage.AlertRecord

	if store != nil {
		since := time.Now().UTC().Add(-24 * time.Hour)
		for _, r := range results {
			if st, err := store.TargetStats(ctx, r.TargetName, since); err == nil && st.TotalChecks > 0 {
				uptimes[r.TargetName] = st.UptimePct
			}
			if h, err := store.RecentChecks(ctx, r.TargetName, 24); err == nil {
				history[r.TargetName] = h
			}
		}
		if al, err := store.RecentAlerts(ctx, 40); err == nil {
			recentAlerts = al
		}
	}

	return pollResult{
		results: results,
		alerts:  recentAlerts,
		uptimes: uptimes,
		history: history,
		seeded:  seeded,
		at:      time.Now().UTC(),
	}
}

func formatSnapshotExportJSON(results []collector.CheckResult) string {
	b, _ := json.MarshalIndent(results, "", "  ")
	return string(b)
}

var waveLevels = []rune{' ', '▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

type waveformGraphProps struct {
	Values []float64
	Width  int
	Height int
	PeakFg rtx.Color
	MidFg  rtx.Color
	BaseFg rtx.Color
	DimFg  rtx.Color
}

// waveformGraph renders a multi-row vertical block waveform with a 3-tier color gradient.
func waveformGraph(_ *rtx.C, p waveformGraphProps) rtx.Node {
	w := max(8, p.Width)
	h := max(2, p.Height)

	// Right-align samples into w columns
	cols := make([]float64, w)
	hasData := len(p.Values) > 0
	if hasData {
		startSrc := max(0, len(p.Values)-w)
		offset := w - (len(p.Values) - startSrc)
		for i := startSrc; i < len(p.Values); i++ {
			cols[offset+(i-startSrc)] = max(0, p.Values[i])
		}
	}

	maxV := 0.0
	for _, v := range cols {
		if v > maxV {
			maxV = v
		}
	}
	if maxV <= 0 {
		maxV = 1.0
	}

	totalSubLevels := h * 8
	rows := make([]rtx.Node, h)

	for row := 0; row < h; row++ {
		bandLow := (h - 1 - row) * 8
		var sb strings.Builder
		sb.Grow(w * 3)
		for col := 0; col < w; col++ {
			if !hasData || (cols[col] == 0 && col < w-len(p.Values)) {
				if row == h-1 {
					sb.WriteRune('·')
				} else {
					sb.WriteByte(' ')
				}
				continue
			}
			norm := cols[col] / maxV
			units := int(norm*float64(totalSubLevels) + 0.5)
			if cols[col] > 0 && units == 0 {
				units = 1
			}
			cellLvl := units - bandLow
			if cellLvl <= 0 {
				if row == h-1 {
					sb.WriteRune('▁')
				} else {
					sb.WriteByte(' ')
				}
			} else if cellLvl >= 8 {
				sb.WriteRune('█')
			} else {
				sb.WriteRune(waveLevels[cellLvl])
			}
		}

		fg := p.BaseFg
		if row == 0 {
			fg = p.PeakFg
		} else if row < h-1 {
			fg = p.MidFg
		}
		if !hasData {
			fg = p.DimFg
		}
		rows[row] = rtx.Text(sb.String()).Fg(fg).NoWrap()
	}

	return rtx.Box(rtx.BoxProps{
		Direction: rtx.Column,
		Width:     rtx.Cells(w),
		Height:    rtx.Cells(h),
	}, rows...)
}

func tempTextColor(theme Theme, r collector.CheckResult) rtx.Color {
	tc, ok := r.Metrics["temp_c"]
	if !ok {
		return theme.Dim
	}
	return tempColor(theme, tc)
}
