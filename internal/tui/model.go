package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Tushar-CodeSpace/geckoo/internal/alert"
	"github.com/Tushar-CodeSpace/geckoo/internal/collector"
	"github.com/Tushar-CodeSpace/geckoo/internal/config"
	"github.com/Tushar-CodeSpace/geckoo/internal/daemon"
	"github.com/Tushar-CodeSpace/geckoo/internal/storage"

	"github.com/Tushar-CodeSpace/rtx"
	"github.com/Tushar-CodeSpace/rtx/term"
	"github.com/Tushar-CodeSpace/rtx/ui"
)

type paneFocus int

const (
	paneTargets paneFocus = iota
	paneDetail
	paneStream
)

type viewMode int

const (
	viewOverview viewMode = iota
	viewMatrix
	viewAlerts
	viewTopology
)

type sortMode int

const (
	sortDefault sortMode = iota
	sortSeverity
	sortLatency
	sortName
	sortUptime
)

func (m sortMode) Label() string {
	switch m {
	case sortSeverity:
		return "SEVERITY"
	case sortLatency:
		return "LATENCY"
	case sortName:
		return "NAME"
	case sortUptime:
		return "UPTIME"
	default:
		return "DEFAULT"
	}
}

type streamMode int

const (
	modeLog streamMode = iota
	modeJSON
	modeHex
	modeAlerts
)

const maxStreamEvents = 250

type pollResult struct {
	results []collector.CheckResult
	alerts  []storage.AlertRecord
	uptimes map[string]float64
	history map[string][]storage.CheckLog
	seeded  []collector.CheckResult
	at      time.Time
}

type streamJSONFrame struct {
	Timestamp string             `json:"ts"`
	Target    string             `json:"target"`
	Proto     string             `json:"proto"`
	Status    string             `json:"status"`
	LatencyMs float64            `json:"latency_ms"`
	Endpoint  string             `json:"endpoint"`
	Summary   string             `json:"summary,omitempty"`
	Error     string             `json:"error,omitempty"`
	Metrics   map[string]float64 `json:"metrics,omitempty"`
}

// AppProps configures the rtx-powered NOC mission-control dashboard.
type AppProps struct {
	Ctx             context.Context
	Cfg             config.Config
	Version         string
	Runner          *collector.Runner
	AlertEng        *alert.Engine
	Store           *storage.Store
	Daemon          *daemon.Client
	InitialResults  []collector.CheckResult
	DisableAutoPoll bool
}

type dashboardState struct {
	results []collector.CheckResult
	stream  []collector.CheckResult
	alerts  []storage.AlertRecord
	uptimes map[string]float64
	history map[string][]storage.CheckLog

	view         viewMode
	focus        paneFocus
	sortMode     sortMode
	selected     int
	streamScroll int
	alertScroll  int
	streamMode   streamMode
	pinnedTarget string

	filtering      bool
	filterText     string
	issuesOnly     bool
	showThresholds bool
	paused         bool
	showHelp      bool
	showInspector bool
	paletteOpen   bool
	paletteQuery  string
	paletteIdx    int
	themeIdx      int

	toastText    string
	toastExpires time.Time

	now      time.Time
	lastPoll time.Time
	polling  bool
	seeded   bool
	pollSeq  int
}

type dashAction interface{ isDashAction() }

type (
	actPollStart      struct{}
	actPollDone       struct{ res pollResult }
	actSeedLoaded     struct{ res pollResult }
	actTargetSample   struct {
		res       collector.CheckResult
		alerts    []storage.AlertRecord
		uptimePct float64
		hasUptime bool
	}
	actClockTick      struct{ at time.Time }
	actSetView        struct{ view viewMode }
	actSetFocus       struct{ focus paneFocus }
	actCycleFocus     struct{ delta int }
	actCycleSort      struct{}
	actSelectDelta    struct{ delta int }
	actSelectIndex    struct{ idx int }
	actSelectTarget   struct{ name string }
	actScrollStream   struct{ delta int }
	actScrollAlerts   struct{ delta int }
	actTogglePin      struct{}
	actSetStreamMode  struct{ mode streamMode }
	actToggleJSON     struct{}
	actToggleHex      struct{}
	actToggleAlerts   struct{}
	actToggleThresholds struct{}
	actToggleIssues   struct{}
	actTogglePause    struct{}
	actToggleHelp     struct{}
	actCloseHelp      struct{}
	actToggleInspect  struct{}
	actCloseInspect   struct{}
	actCycleTheme     struct{}
	actOpenPalette    struct{}
	actClosePalette   struct{}
	actPaletteAppend  struct{ text string }
	actPaletteBack    struct{}
	actPaletteMove    struct{ delta int }
	actToast          struct{ text string }
	actEsc            struct{}
	actStartFilter    struct{}
	actFilterCancel   struct{}
	actFilterCommit   struct{}
	actFilterBack     struct{}
	actFilterAppend   struct{ text string }
)

func (actPollStart) isDashAction()     {}
func (actPollDone) isDashAction()      {}
func (actSeedLoaded) isDashAction()    {}
func (actTargetSample) isDashAction()  {}
func (actClockTick) isDashAction()     {}
func (actSetView) isDashAction()       {}
func (actSetFocus) isDashAction()      {}
func (actCycleFocus) isDashAction()    {}
func (actCycleSort) isDashAction()     {}
func (actSelectDelta) isDashAction()   {}
func (actSelectIndex) isDashAction()   {}
func (actSelectTarget) isDashAction()  {}
func (actScrollStream) isDashAction()  {}
func (actScrollAlerts) isDashAction()  {}
func (actTogglePin) isDashAction()     {}
func (actSetStreamMode) isDashAction() {}
func (actToggleJSON) isDashAction()       {}
func (actToggleHex) isDashAction()        {}
func (actToggleAlerts) isDashAction()     {}
func (actToggleThresholds) isDashAction() {}
func (actToggleIssues) isDashAction()     {}
func (actTogglePause) isDashAction()   {}
func (actToggleHelp) isDashAction()    {}
func (actCloseHelp) isDashAction()     {}
func (actToggleInspect) isDashAction() {}
func (actCloseInspect) isDashAction()  {}
func (actCycleTheme) isDashAction()    {}
func (actOpenPalette) isDashAction()   {}
func (actClosePalette) isDashAction()  {}
func (actPaletteAppend) isDashAction() {}
func (actPaletteBack) isDashAction()   {}
func (actPaletteMove) isDashAction()   {}
func (actToast) isDashAction()         {}
func (actEsc) isDashAction()           {}
func (actStartFilter) isDashAction()   {}
func (actFilterCancel) isDashAction()  {}
func (actFilterCommit) isDashAction()  {}
func (actFilterBack) isDashAction()    {}
func (actFilterAppend) isDashAction()  {}

func initialDashboardState(p AppProps) dashboardState {
	now := time.Now().UTC()
	st := dashboardState{
		uptimes: make(map[string]float64),
		history: make(map[string][]storage.CheckLog),
		now:     now,
		polling: !p.DisableAutoPoll,
	}
	if len(p.InitialResults) > 0 {
		st.results = append([]collector.CheckResult(nil), p.InitialResults...)
		st.stream = append([]collector.CheckResult(nil), p.InitialResults...)
		st.lastPoll = now
		st.pollSeq = 1
	}
	return st
}

func dashboardReducer(s dashboardState, act dashAction) dashboardState {
	switch a := act.(type) {
	case actSeedLoaded:
		if !s.seeded && len(a.res.seeded) > 0 {
			nextStream := make([]collector.CheckResult, 0, len(a.res.seeded)+len(s.stream))
			nextStream = append(nextStream, a.res.seeded...)
			nextStream = append(nextStream, s.stream...)
			if len(nextStream) > maxStreamEvents {
				nextStream = nextStream[len(nextStream)-maxStreamEvents:]
			}
			s.stream = nextStream
			s.seeded = true
		}
		if len(a.res.alerts) > 0 && len(s.alerts) == 0 {
			s.alerts = a.res.alerts
		}
		for k, v := range a.res.uptimes {
			if _, exists := s.uptimes[k]; !exists {
				s.uptimes[k] = v
			}
		}
		for k, v := range a.res.history {
			if _, exists := s.history[k]; !exists {
				s.history[k] = v
			}
		}
		if len(a.res.seeded) > 0 {
			nextHist := make(map[string][]storage.CheckLog, len(s.history)+len(a.res.seeded))
			for k, v := range s.history {
				nextHist[k] = v
			}
			seededTargets := make(map[string][]storage.CheckLog)
			// a.res.seeded is oldest-first; iterate backwards to build newest-first rings (max 32).
			for i := len(a.res.seeded) - 1; i >= 0; i-- {
				r := a.res.seeded[i]
				if len(s.history[r.TargetName]) > 0 {
					continue
				}
				if len(seededTargets[r.TargetName]) >= 32 {
					continue
				}
				seededTargets[r.TargetName] = append(seededTargets[r.TargetName], checkResultToLog(r))
			}
			for k, logs := range seededTargets {
				nextHist[k] = logs
			}
			s.history = nextHist
		}

	case actTargetSample:
		s.polling = false
		s.pollSeq++
		s.lastPoll = a.res.Timestamp

		// Update target row in-place or append
		nextResults := append([]collector.CheckResult(nil), s.results...)
		replaced := false
		for i := range nextResults {
			if nextResults[i].TargetName == a.res.TargetName {
				nextResults[i] = a.res
				replaced = true
				break
			}
		}
		if !replaced {
			nextResults = append(nextResults, a.res)
		}
		s.results = nextResults

		// Append to live stream ring
		nextStream := make([]collector.CheckResult, 0, len(s.stream)+1)
		nextStream = append(nextStream, s.stream...)
		nextStream = append(nextStream, a.res)
		if len(nextStream) > maxStreamEvents {
			nextStream = nextStream[len(nextStream)-maxStreamEvents:]
		}
		s.stream = nextStream

		// Prepend to newest-first target history ring (live sparklines!)
		nextHist := make(map[string][]storage.CheckLog, len(s.history)+1)
		for k, v := range s.history {
			nextHist[k] = v
		}
		prevLogs := nextHist[a.res.TargetName]
		entry := checkResultToLog(a.res)
		updatedLogs := make([]storage.CheckLog, 0, min(32, len(prevLogs)+1))
		updatedLogs = append(updatedLogs, entry)
		for i := 0; i < len(prevLogs) && len(updatedLogs) < 32; i++ {
			updatedLogs = append(updatedLogs, prevLogs[i])
		}
		nextHist[a.res.TargetName] = updatedLogs
		s.history = nextHist

		if a.hasUptime {
			nextUp := make(map[string]float64, len(s.uptimes)+1)
			for k, v := range s.uptimes {
				nextUp[k] = v
			}
			nextUp[a.res.TargetName] = a.uptimePct
			s.uptimes = nextUp
		}

		if len(a.alerts) > 0 {
			nextAlerts := make([]storage.AlertRecord, 0, min(40, len(a.alerts)+len(s.alerts)))
			nextAlerts = append(nextAlerts, a.alerts...)
			for i := 0; i < len(s.alerts) && len(nextAlerts) < 40; i++ {
				nextAlerts = append(nextAlerts, s.alerts[i])
			}
			s.alerts = nextAlerts
		}

		clampSelection(&s)

	case actPollStart:
		s.polling = true
	case actPollDone:
		s.polling = false
		s.pollSeq++
		s.results = a.res.results
		s.alerts = a.res.alerts
		s.uptimes = a.res.uptimes
		s.history = a.res.history
		s.lastPoll = a.res.at

		nextStream := make([]collector.CheckResult, 0, len(s.stream)+len(a.res.seeded)+len(a.res.results))
		nextStream = append(nextStream, s.stream...)
		if !s.seeded && len(a.res.seeded) > 0 {
			nextStream = append(nextStream, a.res.seeded...)
			s.seeded = true
		}
		nextStream = append(nextStream, a.res.results...)
		if len(nextStream) > maxStreamEvents {
			nextStream = nextStream[len(nextStream)-maxStreamEvents:]
		}
		s.stream = nextStream

		clampSelection(&s)

	case actClockTick:
		s.now = a.at.UTC()
		if s.toastText != "" && !s.toastExpires.IsZero() && s.now.After(s.toastExpires) {
			s.toastText = ""
		}

	case actSetView:
		s.view = a.view
		s.paletteOpen = false

	case actSetFocus:
		s.focus = a.focus

	case actCycleFocus:
		s.focus = paneFocus((int(s.focus) + a.delta + 3) % 3)

	case actCycleSort:
		s.sortMode = sortMode((int(s.sortMode) + 1) % 5)
		s.selected = 0
		s.toastText = "Sort: " + s.sortMode.Label()
		s.toastExpires = s.now.Add(3 * time.Second)

	case actSelectDelta:
		list := visibleTargets(s)
		if len(list) == 0 {
			s.selected = 0
			return s
		}
		s.selected = max(0, min(len(list)-1, s.selected+a.delta))

	case actSelectIndex:
		list := visibleTargets(s)
		if a.idx >= 0 && a.idx < len(list) {
			s.selected = a.idx
		}

	case actSelectTarget:
		list := visibleTargets(s)
		for i, r := range list {
			if r.TargetName == a.name {
				s.selected = i
				s.view = viewOverview
				break
			}
		}

	case actScrollStream:
		s.streamScroll = max(0, s.streamScroll+a.delta)

	case actScrollAlerts:
		maxScr := max(0, len(s.alerts)-1)
		s.alertScroll = max(0, min(maxScr, s.alertScroll+a.delta))

	case actTogglePin:
		if sel, ok := selectedFromState(s); ok {
			if s.pinnedTarget == sel.TargetName {
				s.pinnedTarget = ""
				s.toastText = "Stream unpinned"
			} else {
				s.pinnedTarget = sel.TargetName
				s.toastText = "Pinned stream: " + sel.TargetName
			}
			s.toastExpires = s.now.Add(3 * time.Second)
			s.streamScroll = 0
		}

	case actSetStreamMode:
		s.streamMode = a.mode
		s.streamScroll = 0

	case actToggleJSON:
		if s.streamMode == modeLog {
			s.streamMode = modeJSON
		} else {
			s.streamMode = modeLog
		}
		s.streamScroll = 0

	case actToggleHex:
		if s.streamMode == modeHex {
			s.streamMode = modeLog
		} else {
			s.streamMode = modeHex
		}
		s.streamScroll = 0

	case actToggleAlerts:
		if s.streamMode == modeAlerts {
			s.streamMode = modeLog
		} else {
			s.streamMode = modeAlerts
		}
		s.streamScroll = 0

	case actToggleThresholds:
		s.showThresholds = !s.showThresholds

	case actToggleIssues:
		s.issuesOnly = !s.issuesOnly
		clampSelection(&s)

	case actTogglePause:
		s.paused = !s.paused
		if s.paused {
			s.toastText = "Polling paused"
		} else {
			s.toastText = "Polling resumed"
		}
		s.toastExpires = s.now.Add(3 * time.Second)

	case actToggleHelp:
		s.showHelp = !s.showHelp
		if s.showHelp {
			s.showInspector = false
			s.paletteOpen = false
		}

	case actCloseHelp:
		s.showHelp = false

	case actToggleInspect:
		if _, ok := selectedFromState(s); ok {
			s.showInspector = !s.showInspector
			if s.showInspector {
				s.showHelp = false
				s.paletteOpen = false
			}
		}

	case actCloseInspect:
		s.showInspector = false

	case actCycleTheme:
		s.themeIdx = (s.themeIdx + 1) % len(nocThemes)
		s.toastText = "Theme: " + nocThemes[s.themeIdx].Name
		s.toastExpires = s.now.Add(3 * time.Second)

	case actOpenPalette:
		s.paletteOpen = true
		s.paletteQuery = ""
		s.paletteIdx = 0
		s.showHelp = false
		s.showInspector = false

	case actClosePalette:
		s.paletteOpen = false

	case actPaletteAppend:
		s.paletteQuery += a.text
		s.paletteIdx = 0

	case actPaletteBack:
		if len(s.paletteQuery) > 0 {
			runes := []rune(s.paletteQuery)
			s.paletteQuery = string(runes[:len(runes)-1])
			s.paletteIdx = 0
		}

	case actPaletteMove:
		s.paletteIdx = max(0, s.paletteIdx+a.delta)

	case actToast:
		s.toastText = a.text
		s.toastExpires = s.now.Add(3 * time.Second)

	case actEsc:
		if s.paletteOpen {
			s.paletteOpen = false
		} else if s.showHelp {
			s.showHelp = false
		} else if s.showInspector {
			s.showInspector = false
		} else if s.pinnedTarget != "" {
			s.pinnedTarget = ""
			s.streamScroll = 0
		} else if s.issuesOnly {
			s.issuesOnly = false
			clampSelection(&s)
		} else if s.filterText != "" {
			s.filterText = ""
			s.selected = 0
		}

	case actStartFilter:
		s.filtering = true

	case actFilterCancel:
		s.filtering = false

	case actFilterCommit:
		s.filtering = false
		s.selected = 0

	case actFilterBack:
		if len(s.filterText) > 0 {
			runes := []rune(s.filterText)
			s.filterText = string(runes[:len(runes)-1])
			s.selected = 0
		}

	case actFilterAppend:
		s.filterText += a.text
		s.selected = 0
	}
	return s
}

func visibleTargets(s dashboardState) []collector.CheckResult {
	filtered := filterCheckResults(s.results, s.filterText, s.issuesOnly)
	return sortedCheckResults(filtered, s.sortMode, s.uptimes)
}

func clampSelection(s *dashboardState) {
	list := visibleTargets(*s)
	if len(list) == 0 {
		s.selected = 0
	} else if s.selected >= len(list) {
		s.selected = len(list) - 1
	}
}

// NewRootNode builds the root rtx component tree (exported for headless testing).
func NewRootNode(props AppProps) rtx.Node {
	if props.Version == "" {
		props.Version = "0.1.0"
	}
	if props.Ctx == nil {
		props.Ctx = context.Background()
	}
	return rtx.El(geckooApp, props)
}

// Run launches the interactive rtx-based NOC TUI.
func Run(ctx context.Context, cfg config.Config, version string, runner *collector.Runner, alertEng *alert.Engine, store *storage.Store, daemonCli ...*daemon.Client) error {
	var dc *daemon.Client
	if len(daemonCli) > 0 {
		dc = daemonCli[0]
	}
	root := NewRootNode(AppProps{
		Ctx:      ctx,
		Cfg:      cfg,
		Version:  version,
		Runner:   runner,
		AlertEng: alertEng,
		Store:    store,
		Daemon:   dc,
	})
	return rtx.Run(root, rtx.WithTabFocus(false))
}

func geckooApp(c *rtx.C, p AppProps) rtx.Node {
	appCtrl := rtx.UseApp(c)
	w, h := rtx.UseWindowSize(c)
	state, dispatch := rtx.UseReducer(c, dashboardReducer, initialDashboardState(p))
	pollingFlag := rtx.UseRef(c, (*atomic.Bool)(nil))
	if pollingFlag.Current == nil {
		pollingFlag.Current = &atomic.Bool{}
	}
	pausedFlag := rtx.UseRef(c, (*atomic.Bool)(nil))
	if pausedFlag.Current == nil {
		pausedFlag.Current = &atomic.Bool{}
	}
	pausedFlag.Current.Store(state.paused)

	triggerPoll := rtx.UseCallback(c, func(seedHistory bool) {
		if p.Daemon != nil {
			dispatch(actToast{text: "Syncing background daemon..."})
			go func() {
				_ = p.Daemon.Sync(p.Ctx)
			}()
			return
		}
		if p.Runner == nil || !pollingFlag.Current.CompareAndSwap(false, true) {
			return
		}
		dispatch(actPollStart{})
		go func() {
			defer pollingFlag.Current.Store(false)
			res := executePollCycle(p.Ctx, p.Runner, p.AlertEng, p.Store, seedHistory)
			if p.Ctx.Err() != nil {
				return
			}
			dispatch(actPollDone{res: res})
		}()
	}, p.Daemon, p.Runner, p.AlertEng, p.Store)

	exportSnapshot := func() {
		name := fmt.Sprintf("geckoo-snapshot-%s.json", time.Now().UTC().Format("20060102-150405"))
		payload := formatSnapshotExportJSON(visibleTargets(state))
		if err := os.WriteFile(name, []byte(payload), 0o644); err != nil {
			dispatch(actToast{text: "Export failed: " + err.Error()})
			return
		}
		dispatch(actToast{text: "Exported " + name})
	}

	burstProbeSelected := func() {
		sel, ok := selectedFromState(state)
		if !ok {
			return
		}
		targetName := sel.TargetName
		dispatch(actToast{text: "BURST 5x " + targetName})
		if p.Daemon != nil {
			go func() {
				_ = p.Daemon.Burst(p.Ctx, targetName)
			}()
			return
		}
		if p.Runner == nil {
			return
		}
		go func() {
			for _, job := range p.Runner.Jobs() {
				if job.Name != targetName {
					continue
				}
				for i := 0; i < 5; i++ {
					if p.Ctx.Err() != nil {
						return
					}
					res := job.Run(p.Ctx)
					dispatch(actTargetSample{res: res})
					time.Sleep(35 * time.Millisecond)
				}
				return
			}
		}()
	}

	paletteCmds := []paletteCommand{
		{ID: "view:overview", Label: "View: NOC Overview", Hint: "F1", Run: func() { dispatch(actSetView{view: viewOverview}) }},
		{ID: "view:matrix", Label: "View: Fleet Matrix", Hint: "F2", Run: func() { dispatch(actSetView{view: viewMatrix}) }},
		{ID: "view:alerts", Label: "View: Alert Center", Hint: "F3", Run: func() { dispatch(actSetView{view: viewAlerts}) }},
		{ID: "view:topology", Label: "View: Protocol Topology", Hint: "F4", Run: func() { dispatch(actSetView{view: viewTopology}) }},
		{ID: "burst", Label: "Burst Probe Selected Host (5x)", Hint: "g", Run: func() { dispatch(actClosePalette{}); burstProbeSelected() }},
		{ID: "hex", Label: "Toggle HEX Packet Stream", Hint: "w", Run: func() { dispatch(actClosePalette{}); dispatch(actToggleHex{}) }},
		{ID: "sync", Label: "Trigger Immediate Poll Sync", Hint: "r", Run: func() { dispatch(actClosePalette{}); triggerPoll(false) }},
		{ID: "pause", Label: "Pause / Resume Auto Polling", Hint: "p", Run: func() { dispatch(actClosePalette{}); dispatch(actTogglePause{}) }},
		{ID: "sort", Label: "Cycle Target Sort Order", Hint: "s", Run: func() { dispatch(actClosePalette{}); dispatch(actCycleSort{}) }},
		{ID: "issues", Label: "Toggle Issues-Only Filter", Hint: "e", Run: func() { dispatch(actClosePalette{}); dispatch(actToggleIssues{}) }},
		{ID: "inspect", Label: "Inspect Selected Target", Hint: "i", Run: func() { dispatch(actClosePalette{}); dispatch(actToggleInspect{}) }},
		{ID: "pin", Label: "Pin / Unpin Telemetry Stream", Hint: "Enter", Run: func() { dispatch(actClosePalette{}); dispatch(actTogglePin{}) }},
		{ID: "theme", Label: "Cycle NOC Color Theme", Hint: "c", Run: func() { dispatch(actClosePalette{}); dispatch(actCycleTheme{}) }},
		{ID: "export", Label: "Export Fleet JSON Snapshot", Hint: "x", Run: func() { dispatch(actClosePalette{}); exportSnapshot() }},
		{ID: "help", Label: "Show Keybindings Help", Hint: "?", Run: func() { dispatch(actClosePalette{}); dispatch(actToggleHelp{}) }},
		{ID: "quit", Label: "Quit geckoo", Hint: "q", Run: func() { appCtrl.Quit() }},
	}

	rtx.UseEffectOnce(c, func() func() {
		stopWatch := make(chan struct{})
		go func() {
			select {
			case <-p.Ctx.Done():
				appCtrl.Quit()
			case <-stopWatch:
			}
		}()

		if !p.DisableAutoPoll && p.Daemon != nil {
			// Attach to running background geckoo daemon over Unix socket
			subCtx, subCancel := context.WithCancel(p.Ctx)
			go func() {
				if snap, err := p.Daemon.Snapshot(subCtx); err == nil {
					var latest []collector.CheckResult
					for _, r := range snap.Latest {
						latest = append(latest, r)
					}
					sort.Slice(latest, func(i, j int) bool {
						return latest[i].TargetName < latest[j].TargetName
					})
					if len(snap.Stream) > 0 || len(snap.Alerts) > 0 {
						dispatch(actSeedLoaded{res: pollResult{
							seeded: snap.Stream,
							alerts: snap.Alerts,
						}})
					}
					if len(latest) > 0 {
						dispatch(actPollDone{res: pollResult{
							results: latest,
							uptimes: snap.Uptimes,
						}})
					}
					dispatch(actToast{text: "Attached to background daemon"})
				}
				p.Daemon.Subscribe(subCtx, func(evt daemon.StreamEvent) {
					if pausedFlag.Current.Load() {
						return
					}
					dispatch(actTargetSample{
						res:       evt.Result,
						alerts:    evt.Alerts,
						uptimePct: evt.UptimePct,
						hasUptime: evt.HasUptime,
					})
				})
			}()
			return func() {
				subCancel()
				close(stopWatch)
			}
		}

		if !p.DisableAutoPoll && p.Runner != nil {
			// Seed historical SQLite logs & alerts once asynchronously
			if p.Store != nil {
				go func() {
					var seeded []collector.CheckResult
					if prev, err := p.Store.RecentChecks(p.Ctx, "", 60); err == nil {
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
					var recentAlerts []storage.AlertRecord
					if al, err := p.Store.RecentAlerts(p.Ctx, 40); err == nil {
						recentAlerts = al
					}
					if p.Ctx.Err() == nil {
						dispatch(actSeedLoaded{res: pollResult{seeded: seeded, alerts: recentAlerts}})
					}
				}()
			}

			// Launch independent continuous realtime stream per target (no interval sleep!)
			for _, job := range p.Runner.Jobs() {
				j := job
				go func() {
					var lastSaved time.Time
					var lastStatus collector.Status
					for {
						select {
						case <-stopWatch:
							return
						case <-p.Ctx.Done():
							return
						default:
						}

						if pausedFlag.Current.Load() {
							select {
							case <-time.After(100 * time.Millisecond):
								continue
							case <-stopWatch:
								return
							case <-p.Ctx.Done():
								return
							}
						}

						res := j.Run(p.Ctx)
						if p.Ctx.Err() != nil {
							return
						}

						var newAlerts []storage.AlertRecord
						var fired []alert.Event
						if p.AlertEng != nil {
							fired = p.AlertEng.Evaluate(p.Ctx, []collector.CheckResult{res})
							for _, evt := range fired {
								newAlerts = append(newAlerts, storage.AlertRecord{
									Timestamp:  evt.Timestamp,
									TargetName: evt.TargetName,
									Severity:   string(evt.Severity),
									Rule:       evt.Rule,
									Message:    evt.Message,
									Delivered:  evt.Delivered,
								})
							}
						}

						var upPct float64
						var hasUp bool
						now := time.Now().UTC()
						if p.Store != nil && (now.Sub(lastSaved) >= time.Second || res.Status != lastStatus || len(fired) > 0) {
							_ = p.Store.SaveResults(p.Ctx, []collector.CheckResult{res})
							for _, al := range newAlerts {
								_ = p.Store.SaveAlert(p.Ctx, al)
							}
							if st, err := p.Store.TargetStats(p.Ctx, res.TargetName, now.Add(-24*time.Hour)); err == nil && st.TotalChecks > 0 {
								upPct = st.UptimePct
								hasUp = true
							}
							lastSaved = now
							lastStatus = res.Status
						}

						dispatch(actTargetSample{
							res:       res,
							alerts:    newAlerts,
							uptimePct: upPct,
							hasUptime: hasUp,
						})

						// Brief yield so fast local/loopback probes stream smoothly without 100% CPU spin
						select {
						case <-time.After(150 * time.Millisecond):
						case <-stopWatch:
							return
						case <-p.Ctx.Done():
							return
						}
					}
				}()
			}
		}

		return func() {
			close(stopWatch)
		}
	})

	rtx.UseInterval(c, time.Second, func() {
		dispatch(actClockTick{at: time.Now().UTC()})
	})

	rtx.UsePaste(c, func(ev term.PasteEvent) {
		clean := strings.ReplaceAll(strings.ReplaceAll(ev.Text, "\r", ""), "\n", " ")
		if clean == "" {
			return
		}
		if state.paletteOpen {
			dispatch(actPaletteAppend{text: clean})
		} else if state.filtering {
			dispatch(actFilterAppend{text: clean})
		}
	})

	rtx.UseInput(c, func(ev term.KeyEvent) {
		if ev.Key == term.KeyRune && ev.Mod == term.ModCtrl && ev.Rune == 'c' {
			appCtrl.Quit()
			return
		}

		// Command Palette modal intercepts input when open
		if state.paletteOpen {
			matches := filterPaletteCommands(paletteCmds, state.paletteQuery)
			switch {
			case ev.Key == term.KeyEscape:
				dispatch(actClosePalette{})
			case ev.Key == term.KeyUp:
				dispatch(actPaletteMove{delta: -1})
			case ev.Key == term.KeyDown:
				if len(matches) > 0 && state.paletteIdx < min(8, len(matches)-1) {
					dispatch(actPaletteMove{delta: 1})
				}
			case ev.Key == term.KeyEnter:
				if len(matches) > 0 {
					idx := min(state.paletteIdx, len(matches)-1)
					matches[idx].Run()
				}
			case ev.Key == term.KeyBackspace || (ev.Key == term.KeyRune && ev.Mod == term.ModCtrl && ev.Rune == 'h'):
				dispatch(actPaletteBack{})
			case ev.IsChar():
				dispatch(actPaletteAppend{text: string(ev.Rune)})
			}
			return
		}

		if state.filtering {
			switch {
			case ev.Key == term.KeyEscape:
				dispatch(actFilterCancel{})
			case ev.Key == term.KeyEnter:
				dispatch(actFilterCommit{})
			case ev.Key == term.KeyBackspace || (ev.Key == term.KeyRune && ev.Mod == term.ModCtrl && ev.Rune == 'h'):
				dispatch(actFilterBack{})
			case ev.IsChar():
				dispatch(actFilterAppend{text: string(ev.Rune)})
			}
			return
		}

		if ev.Key == term.KeyRune && ev.Mod == term.ModCtrl && (ev.Rune == 'k' || ev.Rune == 'p') {
			dispatch(actOpenPalette{})
			return
		}

		switch ev.Key {
		case term.KeyF1:
			dispatch(actSetView{view: viewOverview})
		case term.KeyF2:
			dispatch(actSetView{view: viewMatrix})
		case term.KeyF3:
			dispatch(actSetView{view: viewAlerts})
		case term.KeyF4:
			dispatch(actSetView{view: viewTopology})
		case term.KeyEscape:
			dispatch(actEsc{})
		case term.KeyTab:
			if ev.Mod&term.ModShift != 0 {
				dispatch(actCycleFocus{delta: -1})
			} else {
				dispatch(actCycleFocus{delta: 1})
			}
		case term.KeyEnter:
			dispatch(actTogglePin{})
		case term.KeyUp:
			handleVerticalMove(state, dispatch, -1)
		case term.KeyDown:
			handleVerticalMove(state, dispatch, 1)
		case term.KeyPageUp:
			handleVerticalMove(state, dispatch, -5)
		case term.KeyPageDown:
			handleVerticalMove(state, dispatch, 5)
		case term.KeyRune:
			if !ev.IsChar() {
				return
			}
			switch ev.Rune {
			case 'q':
				appCtrl.Quit()
			case ':':
				dispatch(actOpenPalette{})
			case '?':
				dispatch(actToggleHelp{})
			case 'i':
				dispatch(actToggleInspect{})
			case 'c':
				dispatch(actCycleTheme{})
			case 'e':
				dispatch(actToggleIssues{})
			case 'g':
				burstProbeSelected()
			case 'w':
				dispatch(actToggleHex{})
			case 'v':
				dispatch(actToggleThresholds{})
			case 's':
				dispatch(actCycleSort{})
			case 'p':
				dispatch(actTogglePause{})
			case 'x':
				exportSnapshot()
			case '1':
				dispatch(actSetFocus{focus: paneTargets})
			case '2':
				dispatch(actSetFocus{focus: paneDetail})
			case '3':
				dispatch(actSetFocus{focus: paneStream})
			case '/':
				dispatch(actStartFilter{})
			case 't':
				dispatch(actToggleJSON{})
			case 'a':
				dispatch(actToggleAlerts{})
			case 'r':
				triggerPoll(false)
			case 'k':
				handleVerticalMove(state, dispatch, -1)
			case 'j':
				handleVerticalMove(state, dispatch, 1)
			}
		}
	})

	theme := nocThemes[state.themeIdx%len(nocThemes)]

	if w < 40 || h < 18 {
		return themeCtx.Provide(theme,
			rtx.Box(rtx.BoxProps{
				Width:   rtx.Cells(w),
				Height:  rtx.Cells(h),
				Bg:      theme.Surface,
				Align:   rtx.AlignCenter,
				Justify: rtx.JustifyCenter,
			}, rtx.Text("Terminal too small — resize to at least 40x18.").Fg(theme.Warn)),
		)
	}

	filtered := visibleTargets(state)
	sel, hasSel := selectedFromState(state)

	// Chrome = 3 (topBanner) + 1 (filterBar) + 1 (commandDock) = 5
	bodyH := max(12, h-5)

	var bodyNode rtx.Node
	switch state.view {
	case viewMatrix:
		bodyNode = rtx.Box(rtx.BoxProps{Width: rtx.Percent(100), Height: rtx.Cells(bodyH)},
			rtx.El(fleetMatrixView, fleetMatrixProps{
				Results:     filtered,
				Selected:    state.selected,
				Sort:        state.sortMode,
				Uptimes:     state.uptimes,
				History:     state.history,
				OnSelect:    func(i int) { dispatch(actSelectIndex{idx: i}) },
				OnInspect:   func(_ int) { dispatch(actToggleInspect{}) },
				OnCycleSort: func() { dispatch(actCycleSort{}) },
			}),
		)
	case viewAlerts:
		bodyNode = rtx.Box(rtx.BoxProps{Width: rtx.Percent(100), Height: rtx.Cells(bodyH)},
			rtx.El(alertCenterView, alertCenterProps{
				Alerts: state.alerts,
				Scroll: state.alertScroll,
			}),
		)
	case viewTopology:
		bodyNode = rtx.Box(rtx.BoxProps{Width: rtx.Percent(100), Height: rtx.Cells(bodyH)},
			rtx.El(topologyView, topologyViewProps{
				Results: filtered,
				OnPick:  func(name string) { dispatch(actSelectTarget{name: name}) },
			}),
		)
	default:
		bodyNode = buildOverviewBody(state, filtered, sel, hasSel, p.Cfg, w, bodyH, dispatch)
	}

	return themeCtx.Provide(theme,
		rtx.Box(rtx.BoxProps{
			Direction: rtx.Column,
			Width:     rtx.Cells(w),
			Height:    rtx.Cells(h),
			Bg:        theme.Surface,
		},
			rtx.El(topBanner, topBannerProps{
				Results:      state.results,
				View:         state.view,
				AlertsCount:  len(state.alerts),
				Polling:      state.polling,
				Paused:       state.paused,
				PollSeq:      state.pollSeq,
				ThemeName:    theme.Name,
				Now:          state.now,
				Version:      p.Version,
				Daemon:       p.Daemon != nil,
				OnSelectView: func(v viewMode) { dispatch(actSetView{view: v}) },
			}),
			rtx.El(filterBar, filterBarProps{
				Filtering:  state.filtering,
				FilterText: state.filterText,
				Alerts:     state.alerts,
				IssuesOnly: state.issuesOnly,
				Sort:       state.sortMode,
				Toast:      state.toastText,
			}),
			rtx.ErrorBoundary(func(err any, reset func()) rtx.Node {
				return rtx.Box(rtx.BoxProps{
					Direction:   rtx.Column,
					Width:       rtx.Percent(100),
					Height:      rtx.Cells(bodyH),
					Border:      rtx.BorderRounded,
					BorderColor: theme.Down,
					BorderTitle: "UI FAULT RECOVERED",
					Bg:          theme.CardBg,
					Padding:     rtx.PadAll(1),
					Gap:         1,
				},
					rtx.Textf("Dashboard pane panic isolated: %v", err).Bold().Fg(theme.Down),
					rtx.Text("Press [r] to refresh or [q] to exit.").Fg(theme.Muted),
				)
			}, bodyNode),
			rtx.El(commandBar, commandBarProps{
				Focus:        state.focus,
				View:         state.view,
				Selected:     sel,
				HasSel:       hasSel,
				PinnedTarget: state.pinnedTarget,
			}),

			ui.Modal(ui.ModalProps{
				Open:        state.showHelp,
				Title:       "[?] GECKOO NOC KEYBINDINGS",
				Width:       rtx.Cells(min(84, max(48, w-8))),
				Height:      rtx.Cells(21),
				BorderColor: theme.BorderAct,
				Bg:          theme.HeaderBg,
				OnClose:     func() { dispatch(actCloseHelp{}) },
			},
				rtx.Box(rtx.BoxProps{Direction: rtx.Column, Width: rtx.Percent(100)},
					rtx.Text("WORKSPACES & COMMANDS").Bold().Fg(theme.Accent).NoWrap(),
					rtx.Text("  F1 / F2 / F3 / F4  Switch views: Overview, Fleet Matrix, Alert Center, Topology").NoWrap(),
					rtx.Text("  Ctrl+K or :        Open fuzzy Command Palette").NoWrap(),
					rtx.Text("  Tab / Shift+Tab    Cycle active pane ([1] Targets, [2] Vitals, [3] Stream)").NoWrap(),
					rtx.Text("  1 / 2 / 3          Jump directly to pane 1, 2, or 3 (or click any pane)").NoWrap(),
					rtx.Text("  j/k, ↑/↓, PgUp/Dn  Navigate hosts or scroll active stream / alert log").NoWrap(),
					rtx.Text("  /                  Live filter targets & stream (Enter apply, Esc clear)").NoWrap(),
					rtx.Text("  s / e              Cycle sort mode (Severity/Latency/Name/Uptime) / Issues-Only").NoWrap(),
					rtx.Text("  Enter / i          Pin stream to host / Open Deep Target Inspector").NoWrap(),
					rtx.Text("  g / v              Burst probe 5x on selected host / Toggle threshold overlay").NoWrap(),
					rtx.Text("  t / w / a          Switch stream mode: LOG / JSON / HEX sniffer / ALERTS").NoWrap(),
					rtx.Text("  p / r / x          Pause-resume polling / Immediate poll / Export JSON snapshot").NoWrap(),
					rtx.Text("  c / ? / q          Cycle theme / Toggle help / Quit").NoWrap(),
				),
			),

			ui.Modal(ui.ModalProps{
				Open:        state.showInspector && hasSel,
				Title:       fmt.Sprintf("[i] TARGET INSPECTOR :: %s", sel.TargetName),
				Width:       rtx.Cells(min(92, max(50, w-6))),
				Height:      rtx.Cells(min(24, max(14, h-4))),
				BorderColor: theme.Accent,
				Bg:          theme.HeaderBg,
				OnClose:     func() { dispatch(actCloseInspect{}) },
			},
				rtx.WhenFunc(hasSel, func() rtx.Node {
					return rtx.El(inspectorModalBody, inspectorBodyProps{
						Result:  sel,
						History: state.history[sel.TargetName],
						Uptime:  state.uptimes[sel.TargetName],
						HasUp:   func() bool { _, ok := state.uptimes[sel.TargetName]; return ok }(),
					})
				}),
			),

			rtx.El(commandPaletteModal, commandPaletteProps{
				Open:     state.paletteOpen,
				Query:    state.paletteQuery,
				Selected: state.paletteIdx,
				Commands: paletteCmds,
				OnClose:  func() { dispatch(actClosePalette{}) },
			}),
		),
	)
}

func handleVerticalMove(state dashboardState, dispatch func(dashAction), delta int) {
	switch state.view {
	case viewAlerts:
		dispatch(actScrollAlerts{delta: delta})
	case viewOverview:
		if state.focus == paneStream {
			// Stream is newest-first; Up (-1) scrolls older (+1), Down (+1) scrolls newer (-1)
			dispatch(actScrollStream{delta: -delta})
		} else {
			dispatch(actSelectDelta{delta: delta})
		}
	default:
		dispatch(actSelectDelta{delta: delta})
	}
}

func buildOverviewBody(
	state dashboardState,
	filtered []collector.CheckResult,
	sel collector.CheckResult,
	hasSel bool,
	cfg config.Config,
	w, bodyH int,
	dispatch func(dashAction),
) rtx.Node {
	if w < 104 || bodyH < 20 {
		h1 := max(6, bodyH/3)
		h2 := max(6, bodyH/3)
		h3 := max(6, bodyH-h1-h2)
		return rtx.Box(rtx.BoxProps{
			Direction: rtx.Column,
			Width:     rtx.Percent(100),
			Height:    rtx.Cells(bodyH),
		},
			rtx.El(targetsPane, targetsPaneProps{
				Results:     filtered,
				TotalCount:  len(state.results),
				Selected:    state.selected,
				Uptimes:     state.uptimes,
				History:     state.history,
				IssuesOnly:  state.issuesOnly,
				Sort:        state.sortMode,
				Active:      state.focus == paneTargets,
				Width:       rtx.Percent(100),
				Height:      rtx.Cells(h1),
				InnerWidth:  max(48, w-4),
				MaxRows:     max(1, h1-4),
				OnFocus:     func() { dispatch(actSetFocus{focus: paneTargets}) },
				OnSelectIdx: func(i int) { dispatch(actSelectIndex{idx: i}) },
			}),
			rtx.El(detailPane, detailPaneProps{
				Selected:       sel,
				HasSel:         hasSel,
				Uptimes:        state.uptimes,
				History:        state.history,
				Cfg:            cfg,
				ShowThresholds: state.showThresholds,
				Active:         state.focus == paneDetail,
				Width:          rtx.Percent(100),
				Height:         rtx.Cells(h2),
				OnFocus:        func() { dispatch(actSetFocus{focus: paneDetail}) },
			}),
			rtx.El(streamPane, streamPaneProps{
				State:      state,
				Active:     state.focus == paneStream,
				Width:      rtx.Percent(100),
				Height:     rtx.Cells(h3),
				InnerWidth: max(48, w-4),
				MaxRows:    max(1, h3-4),
				OnFocus:    func() { dispatch(actSetFocus{focus: paneStream}) },
				OnScroll:   func(d int) { dispatch(actScrollStream{delta: d}) },
				OnSetMode:  func(m streamMode) { dispatch(actSetStreamMode{mode: m}) },
			}),
		)
	}

	// Top 3-card Graph & Vitals Deck (7 rows tall) + Bottom Split Workspace
	graphDeckH := 7
	splitH := max(10, bodyH-graphDeckH)
	leftW := max(54, (w*42)/100)
	rightW := max(30, w-leftW-1)
	topRightH := max(7, (splitH*42)/100)
	botRightH := max(7, splitH-topRightH)

	return rtx.Box(rtx.BoxProps{
		Direction: rtx.Column,
		Width:     rtx.Percent(100),
		Height:    rtx.Cells(bodyH),
	},
		rtx.El(telemetryGraphDeck, graphDeckProps{
			Results:  state.results,
			Stream:   state.stream,
			Selected: sel,
			HasSel:   hasSel,
			History:  state.history,
			Uptimes:  state.uptimes,
			PollSeq:  state.pollSeq,
			TotalW:   w,
			Height:   graphDeckH,
		}),
		rtx.Box(rtx.BoxProps{
			Direction: rtx.Row,
			Width:     rtx.Percent(100),
			Height:    rtx.Cells(splitH),
			Gap:       1,
		},
			rtx.El(targetsPane, targetsPaneProps{
				Results:     filtered,
				TotalCount:  len(state.results),
				Selected:    state.selected,
				Uptimes:     state.uptimes,
				History:     state.history,
				IssuesOnly:  state.issuesOnly,
				Sort:        state.sortMode,
				Active:      state.focus == paneTargets,
				Width:       rtx.Cells(leftW),
				Height:      rtx.Percent(100),
				InnerWidth:  max(48, leftW-4),
				MaxRows:     max(1, splitH-4),
				OnFocus:     func() { dispatch(actSetFocus{focus: paneTargets}) },
				OnSelectIdx: func(i int) { dispatch(actSelectIndex{idx: i}) },
			}),
			rtx.Box(rtx.BoxProps{
				Direction: rtx.Column,
				Width:     rtx.Cells(rightW),
				Height:    rtx.Percent(100),
			},
				rtx.El(detailPane, detailPaneProps{
					Selected:       sel,
					HasSel:         hasSel,
					Uptimes:        state.uptimes,
					History:        state.history,
					Cfg:            cfg,
					ShowThresholds: state.showThresholds,
					Active:         state.focus == paneDetail,
					Width:          rtx.Percent(100),
					Height:         rtx.Cells(topRightH),
					OnFocus:        func() { dispatch(actSetFocus{focus: paneDetail}) },
				}),
				rtx.El(streamPane, streamPaneProps{
					State:      state,
					Active:     state.focus == paneStream,
					Width:      rtx.Percent(100),
					Height:     rtx.Cells(botRightH),
					InnerWidth: max(48, rightW-4),
					MaxRows:    max(1, botRightH-4),
					OnFocus:    func() { dispatch(actSetFocus{focus: paneStream}) },
					OnScroll:   func(d int) { dispatch(actScrollStream{delta: d}) },
					OnSetMode:  func(m streamMode) { dispatch(actSetStreamMode{mode: m}) },
				}),
			),
		),
	)
}

type graphDeckProps struct {
	Results  []collector.CheckResult
	Stream   []collector.CheckResult
	Selected collector.CheckResult
	HasSel   bool
	History  map[string][]storage.CheckLog
	Uptimes  map[string]float64
	PollSeq  int
	TotalW   int
	Height   int
}

func telemetryGraphDeck(c *rtx.C, p graphDeckProps) rtx.Node {
	theme := rtx.UseContext(c, themeCtx)

	card1W := max(26, (p.TotalW-2)/3)
	card2W := max(26, (p.TotalW-2)/3)
	card3W := max(24, p.TotalW-2-card1W-card2W)
	waveW := max(10, card3W-4)

	total := len(p.Results)
	up := 0
	for _, r := range p.Results {
		if r.Status == collector.StatusUp {
			up++
		}
	}
	avail := 0.0
	if total > 0 {
		avail = float64(up) / float64(total)
	}
	p50, p95, maxL := percentileLatency(p.Results)

	healthColor := theme.Up
	if avail < 1.0 && avail >= 0.7 {
		healthColor = theme.Warn
	} else if total > 0 && avail < 0.7 {
		healthColor = theme.Down
	}

	// Fleet pulse sparkline + live Heatstrip + throughput rate
	fleetPulse := make([]float64, 0, 24)
	startPulse := max(0, len(p.Stream)-24)
	for _, ev := range p.Stream[startPulse:] {
		fleetPulse = append(fleetPulse, ev.LatencyMs)
	}
	ratePerSec := 0.0
	if len(p.Stream) >= 2 {
		span := p.Stream[len(p.Stream)-1].Timestamp.Sub(p.Stream[startPulse].Timestamp).Seconds()
		if span > 0.05 {
			ratePerSec = float64(len(p.Stream)-startPulse) / span
		}
	}
	heatNodes := make([]rtx.Node, 0, min(16, len(p.Results))+1)
	heatNodes = append(heatNodes, rtx.Text("HEAT").Bold().Fg(theme.Dim).NoWrap())
	for i, r := range p.Results {
		if i >= 16 {
			break
		}
		heatNodes = append(heatNodes, rtx.Text(statusMatrixGlyph(r.Status)).Bold().Fg(statusColor(theme, r.Status)).NoWrap())
	}

	card1 := rtx.Box(rtx.BoxProps{
		Direction:   rtx.Column,
		Width:       rtx.Cells(card1W),
		Height:      rtx.Cells(p.Height),
		FlexShrink:  rtx.FloatPtr(0),
		Border:      rtx.BorderRounded,
		BorderColor: theme.BorderDim,
		BorderTitle: "FLEET PULSE & SLA",
		Bg:          theme.CardBg,
		Padding:     rtx.PadXY(1, 0),
		Justify:     rtx.JustifySpaceEvenly,
		Overflow:    rtx.OverflowClip,
	},
		ui.ProgressBar(ui.ProgressBarProps{
			Label:   "FLEET SLA",
			Value:   avail,
			Width:   14,
			Color:   healthColor,
			TrackFg: theme.BorderDim,
		}),
		rtx.Box(rtx.BoxProps{Direction: rtx.Row, Gap: 2},
			rtx.Textf("P50:%.1fms", p50).Fg(theme.Accent).NoWrap(),
			rtx.Textf("P95:%.1fms", p95).Fg(theme.Primary).NoWrap(),
			rtx.Textf("MAX:%.1fms", maxL).Fg(theme.Muted).NoWrap(),
		),
		rtx.Box(rtx.BoxProps{Direction: rtx.Row, Gap: 1, Align: rtx.AlignCenter},
			rtx.Text("PULSE").Bold().Fg(theme.Dim).NoWrap(),
			ui.Sparkline(fleetPulse, theme.Accent),
			rtx.Textf("%.1f/s #%d", ratePerSec, p.PollSeq).Fg(theme.Dim).NoWrap(),
		),
		rtx.Box(rtx.BoxProps{Direction: rtx.Row, Gap: 1, Align: rtx.AlignCenter}, heatNodes...),
	)

	// Card 2: Host Vitals Gauges
	vitalsTitle := "HOST VITALS"
	var vitalsBody []rtx.Node
	if !p.HasSel {
		vitalsBody = append(vitalsBody, rtx.Text("Awaiting host telemetry...").Fg(theme.Dim).NoWrap())
	} else {
		sel := p.Selected
		vitalsTitle = fmt.Sprintf("VITALS :: %s", truncate(sel.TargetName, 18))
		upTxt := "n/a"
		if u, ok := p.Uptimes[sel.TargetName]; ok {
			upTxt = fmt.Sprintf("%.1f%%", u)
		}
		tempC, hasTemp := sel.Metrics["temp_c"]
		vitalsBody = append(vitalsBody,
			rtx.Box(rtx.BoxProps{Direction: rtx.Row, Gap: 1, Align: rtx.AlignCenter},
				ui.Badge(statusLabel(sel.Status), statusColor(theme, sel.Status), rtx.Black),
				rtx.Text(strings.ToUpper(sel.TargetType)).Bold().Fg(theme.Primary).NoWrap(),
				rtx.Text("UP24H:"+upTxt).Fg(theme.Accent).NoWrap(),
				rtx.When(hasTemp, rtx.Textf("TEMP:%.1f°C", tempC).Bold().Fg(tempColor(theme, tempC)).NoWrap()),
			),
		)
		gauges := buildStackedGauges(theme, sel)
		if len(gauges) > 0 {
			vitalsBody = append(vitalsBody, gauges...)
		} else {
			reachVal := 1.0
			reachCol := theme.Up
			if sel.Status == collector.StatusWarn {
				reachVal = 0.5
				reachCol = theme.Warn
			} else if sel.Status == collector.StatusDown {
				reachVal = 0.0
				reachCol = theme.Down
			}
			vitalsBody = append(vitalsBody,
				ui.ProgressBar(ui.ProgressBarProps{
					Label:   "HEALTH",
					Value:   reachVal,
					Width:   14,
					Color:   reachCol,
					TrackFg: theme.BorderDim,
				}),
				rtx.Text(truncate(sel.Summary, 34)).Fg(theme.Muted).Truncate(),
			)
		}
	}

	card2 := rtx.Box(rtx.BoxProps{
		Direction:   rtx.Column,
		Width:       rtx.Cells(card2W),
		Height:      rtx.Cells(p.Height),
		FlexShrink:  rtx.FloatPtr(0),
		Border:      rtx.BorderRounded,
		BorderColor: theme.BorderDim,
		BorderTitle: vitalsTitle,
		Bg:          theme.CardBg,
		Padding:     rtx.PadXY(1, 0),
		Justify:     rtx.JustifySpaceEvenly,
		Overflow:    rtx.OverflowClip,
	}, vitalsBody...)

	// Card 3: 3-Row Gradient Latency Waveform Graph
	waveTitle := "LATENCY GRAPH"
	var waveVals []float64
	curL := 0.0
	if p.HasSel {
		waveTitle = fmt.Sprintf("LATENCY :: %s", truncate(p.Selected.TargetName, 16))
		waveVals = latencySamples(p.History[p.Selected.TargetName], waveW)
		if len(waveVals) == 0 {
			waveVals = []float64{p.Selected.LatencyMs}
		}
		curL = p.Selected.LatencyMs
	}
	_, avgL, maxWave := latencyStats(waveVals)
	deltaStr := "Δ0.0"
	if len(waveVals) >= 2 {
		d := curL - waveVals[len(waveVals)-2]
		if d >= 0 {
			deltaStr = fmt.Sprintf("Δ+%.1f", d)
		} else {
			deltaStr = fmt.Sprintf("Δ%.1f", d)
		}
	}

	card3 := rtx.Box(rtx.BoxProps{
		Direction:   rtx.Column,
		Width:       rtx.Cells(card3W),
		Height:      rtx.Cells(p.Height),
		FlexShrink:  rtx.FloatPtr(0),
		Border:      rtx.BorderRounded,
		BorderColor: theme.BorderDim,
		BorderTitle: waveTitle,
		Bg:          theme.CardBg,
		Padding:     rtx.PadXY(1, 0),
		Overflow:    rtx.OverflowClip,
	},
		rtx.El(waveformGraph, waveformGraphProps{
			Values: waveVals,
			Width:  waveW,
			Height: 3,
			PeakFg: theme.Up,
			MidFg:  theme.Primary,
			BaseFg: theme.BorderAct,
			DimFg:  theme.Dim,
		}),
		rtx.Box(rtx.BoxProps{Direction: rtx.Row, Gap: 1},
			rtx.Textf("cur:%.1fms", curL).Bold().Fg(theme.Accent).NoWrap(),
			rtx.Text(deltaStr).Fg(theme.Primary).NoWrap(),
			rtx.Textf("avg:%.1f", avgL).Fg(theme.Muted).NoWrap(),
			rtx.Textf("max:%.1f", maxWave).Fg(theme.Warn).NoWrap(),
		),
	)

	return rtx.Box(rtx.BoxProps{
		Direction:  rtx.Row,
		Width:      rtx.Percent(100),
		Height:     rtx.Cells(p.Height),
		Gap:        1,
		FlexShrink: rtx.FloatPtr(0),
	}, card1, card2, card3)
}

func buildStackedGauges(theme Theme, sel collector.CheckResult) []rtx.Node {
	var out []rtx.Node
	addBar := func(label string, val float64, warnAt, critAt float64, maxScale float64) {
		col := theme.Up
		if val >= critAt {
			col = theme.Down
		} else if val >= warnAt {
			col = theme.Warn
		}
		out = append(out, ui.ProgressBar(ui.ProgressBarProps{
			Label:   label,
			Value:   min(1.0, max(0.0, val/maxScale)),
			Width:   12,
			Color:   col,
			TrackFg: theme.BorderDim,
		}))
	}
	if load, ok := sel.Metrics["load_1m"]; ok {
		addBar(fmt.Sprintf("LOAD %.2f", load), load, 4.0, 8.0, 8.0)
	}
	if ram, ok := sel.Metrics["mem_used_pct"]; ok {
		addBar("RAM     ", ram, 85, 95, 100)
	}
	if disk, ok := sel.Metrics["disk_used_pct"]; ok {
		addBar("DISK    ", disk, 85, 95, 100)
	}
	if loss, ok := sel.Metrics["packet_loss_pct"]; ok && len(out) < 3 {
		addBar("PKT LOSS", loss, 5, 25, 100)
	}
	if len(out) > 3 {
		return out[:3]
	}
	return out
}

type topBannerProps struct {
	Results      []collector.CheckResult
	View         viewMode
	AlertsCount  int
	Polling      bool
	Paused       bool
	PollSeq      int
	ThemeName    string
	Now          time.Time
	Version      string
	Daemon       bool
	Toast        string
	OnSelectView func(viewMode)
}

func topBanner(c *rtx.C, p topBannerProps) rtx.Node {
	theme := rtx.UseContext(c, themeCtx)
	up, warn, down := 0, 0, 0
	for _, r := range p.Results {
		switch r.Status {
		case collector.StatusUp:
			up++
		case collector.StatusWarn:
			warn++
		case collector.StatusDown:
			down++
		}
	}

	var pollNode rtx.Node
	switch {
	case p.Paused:
		pollNode = ui.Badge("PAUSED", theme.Warn, rtx.Black)
	case p.Polling && len(p.Results) == 0:
		pollNode = ui.Spinner(ui.SpinnerProps{Label: "SYNC", Color: theme.Warn})
	case p.Daemon:
		pollNode = ui.Badge("● DAEMON", theme.Up, rtx.Black)
	default:
		pollNode = ui.Badge("● LIVE", theme.Up, rtx.Black)
	}

	navTab := func(label string, v viewMode) rtx.Node {
		return rtx.El(viewNavTab, viewNavTabProps{
			Label:  label,
			Active: p.View == v,
			OnClick: func() {
				if p.OnSelectView != nil {
					p.OnSelectView(v)
				}
			},
		})
	}

	return rtx.Box(rtx.BoxProps{
		Direction:   rtx.Row,
		Width:       rtx.Percent(100),
		Height:      rtx.Cells(3),
		FlexShrink:  rtx.FloatPtr(0),
		Border:      rtx.BorderRounded,
		BorderColor: theme.BorderDim,
		Bg:          theme.HeaderBg,
		Padding:     rtx.PadXY(1, 0),
		Justify:     rtx.JustifySpaceBetween,
		Align:       rtx.AlignCenter,
		Overflow:    rtx.OverflowClip,
	},
		rtx.Box(rtx.BoxProps{Direction: rtx.Row, Gap: 1, Align: rtx.AlignCenter, FlexShrink: rtx.FloatPtr(0)},
			ui.Badge("GECKOO", theme.Primary, rtx.Black),
			navTab("F1:OVERVIEW", viewOverview),
			navTab("F2:MATRIX", viewMatrix),
			navTab("F3:ALERTS", viewAlerts),
			navTab("F4:TOPO", viewTopology),
			rtx.Text("|").Fg(theme.Dim).NoWrap(),
			pollNode,
		),
		rtx.Box(rtx.BoxProps{Direction: rtx.Row, Gap: 1, Align: rtx.AlignCenter, FlexShrink: rtx.FloatPtr(0)},
			rtx.Text("THEME:"+p.ThemeName).Fg(theme.Dim).NoWrap(),
			rtx.Text("UTC "+p.Now.Format("15:04:05")).Fg(theme.Muted).NoWrap(),
			ui.Badge(fmt.Sprintf("ON:%d", up), theme.Up, rtx.Black),
			ui.Badge(fmt.Sprintf("DEG:%d", warn), theme.Warn, rtx.Black),
			ui.Badge(fmt.Sprintf("OFF:%d", down), theme.Down, rtx.BrightWhite),
			rtx.Text("v"+p.Version).Fg(theme.Dim).NoWrap(),
		),
	)
}

type viewNavTabProps struct {
	Label   string
	Active  bool
	OnClick func()
}

func viewNavTab(c *rtx.C, p viewNavTabProps) rtx.Node {
	theme := rtx.UseContext(c, themeCtx)
	rtx.UseMouse(c, func(ev term.MouseEvent) {
		if ev.Action == term.MousePress && ev.Button == term.MouseLeft && p.OnClick != nil {
			p.OnClick()
		}
	})
	if p.Active {
		return ui.Badge(p.Label, theme.Accent, rtx.Black)
	}
	return rtx.Text(" " + p.Label + " ").Fg(theme.Muted).NoWrap()
}

type commandBarProps struct {
	Focus        paneFocus
	View         viewMode
	Selected     collector.CheckResult
	HasSel       bool
	PinnedTarget string
}

func commandBar(c *rtx.C, p commandBarProps) rtx.Node {
	theme := rtx.UseContext(c, themeCtx)
	paneName := "targets"
	switch p.Focus {
	case paneDetail:
		paneName = "vitals"
	case paneStream:
		paneName = "stream"
	}

	targetName := "none"
	if p.HasSel {
		targetName = p.Selected.TargetName
	}
	if p.PinnedTarget != "" {
		targetName = p.PinnedTarget + " (pinned)"
	}

	keyHint := func(k, desc string) rtx.Node {
		return rtx.Box(rtx.BoxProps{Direction: rtx.Row, FlexShrink: rtx.FloatPtr(0)},
			rtx.Text("["+k+"] ").Bold().Fg(theme.Primary).NoWrap(),
			rtx.Text(desc).Fg(theme.Muted).NoWrap(),
		)
	}

	return rtx.Box(rtx.BoxProps{
		Direction:  rtx.Row,
		Width:      rtx.Percent(100),
		Height:     rtx.Cells(1),
		FlexShrink: rtx.FloatPtr(0),
		Bg:         theme.HeaderBg,
		Padding:    rtx.PadXY(1, 0),
		Justify:    rtx.JustifySpaceBetween,
		Align:      rtx.AlignCenter,
		Overflow:   rtx.OverflowClip,
	},
		rtx.Box(rtx.BoxProps{Direction: rtx.Row, Gap: 1, FlexShrink: rtx.FloatPtr(1)},
			keyHint("Ctrl+K", "cmd"),
			keyHint("Tab", paneName),
			keyHint("/", "filter"),
			keyHint("g", "burst"),
			keyHint("w", "hex"),
			keyHint("v", "thr"),
			keyHint("s", "sort"),
			keyHint("e", "issues"),
			keyHint("i", "inspect"),
			keyHint("p", "pause"),
			keyHint("c", "theme"),
		),
		rtx.Box(rtx.BoxProps{FlexShrink: rtx.FloatPtr(0)},
			rtx.Text("TARGET="+targetName).Bold().Fg(theme.Accent).NoWrap(),
		),
	)
}

type filterBarProps struct {
	Filtering  bool
	FilterText string
	Alerts     []storage.AlertRecord
	IssuesOnly bool
	Sort       sortMode
	Toast      string
}

func filterBar(c *rtx.C, p filterBarProps) rtx.Node {
	theme := rtx.UseContext(c, themeCtx)
	var body rtx.Node
	switch {
	case p.Filtering:
		body = rtx.Box(rtx.BoxProps{Direction: rtx.Row},
			rtx.Text(p.FilterText).Fg(theme.Accent).NoWrap(),
			rtx.Text("█").Fg(theme.Accent).NoWrap(),
			rtx.Text("  (Enter apply, Esc stop)").Fg(theme.Dim).NoWrap(),
		)
	case p.FilterText != "":
		body = rtx.Box(rtx.BoxProps{Direction: rtx.Row},
			rtx.Text(p.FilterText).Fg(theme.Accent).NoWrap(),
			rtx.Text("  (Esc clear, / edit)").Fg(theme.Dim).NoWrap(),
		)
	default:
		body = rtx.Text("Press / to filter targets, or Ctrl+K / : for Command Palette...").Fg(theme.Dim).NoWrap()
	}

	alertNode := rtx.Text("● ALL SYSTEMS NOMINAL").Fg(theme.Up).NoWrap()
	if len(p.Alerts) > 0 {
		latest := p.Alerts[0]
		alCol := theme.Warn
		if latest.Severity == string(alert.SeverityCritical) {
			alCol = theme.Down
		} else if latest.Severity == string(alert.SeverityRecovery) {
			alCol = theme.Up
		}
		alertNode = rtx.Textf("▲ %s [%s] %s",
			latest.Timestamp.UTC().Format("15:04:05"),
			latest.TargetName,
			truncate(latest.Message, 28),
		).Fg(alCol).Truncate()
	}

	return rtx.Box(rtx.BoxProps{
		Direction:  rtx.Row,
		Width:      rtx.Percent(100),
		Height:     rtx.Cells(1),
		FlexShrink: rtx.FloatPtr(0),
		Padding:    rtx.PadXY(1, 0),
		Justify:    rtx.JustifySpaceBetween,
		Overflow:   rtx.OverflowClip,
	},
		rtx.Box(rtx.BoxProps{Direction: rtx.Row, FlexShrink: rtx.FloatPtr(1)},
			rtx.Text("filter> ").Bold().Fg(theme.Primary).NoWrap(),
			body,
		),
		rtx.Box(rtx.BoxProps{Direction: rtx.Row, Gap: 1, FlexShrink: rtx.FloatPtr(0)},
			rtx.When(p.Toast != "", ui.Badge("⚡ "+p.Toast, theme.Accent, rtx.Black)),
			rtx.When(p.IssuesOnly, ui.Badge("ISSUES ONLY", theme.Warn, rtx.Black)),
			rtx.When(p.Sort != sortDefault, ui.Badge("SORT:"+p.Sort.Label(), theme.Primary, rtx.Black)),
			rtx.When(p.Toast == "", alertNode),
		),
	)
}

const (
	targetColStatusW  = 2
	targetColProtoW   = 5
	targetColStateW   = 8
	targetColLatencyW = 7
	targetColWaveW    = 6
	targetColUptimeW  = 6
)

type targetsPaneProps struct {
	Results     []collector.CheckResult
	TotalCount  int
	Selected    int
	Uptimes     map[string]float64
	History     map[string][]storage.CheckLog
	IssuesOnly  bool
	Sort        sortMode
	Active      bool
	Width       rtx.SizeValue
	Height      rtx.SizeValue
	InnerWidth  int
	MaxRows     int
	OnFocus     func()
	OnSelectIdx func(int)
}

func targetsTargetColWidth(innerW int) int {
	fixedW := targetColStatusW + targetColProtoW + targetColStateW + targetColLatencyW + targetColWaveW + targetColUptimeW + 6
	return max(10, innerW-fixedW)
}

type tableColumn struct {
	w     int
	label string
	right bool
	flex  bool
}

func renderTableHeaderAndRule(theme Theme, innerW int, cols []tableColumn) (rtx.Node, rtx.Node) {
	usedW := max(0, len(cols)-1) // Gap: 1 between columns
	for _, c := range cols {
		if !c.flex {
			usedW += c.w
		}
	}

	hdrCells := make([]rtx.Node, 0, len(cols))
	ruleCells := make([]rtx.Node, 0, len(cols))
	for _, col := range cols {
		w := col.w
		if col.flex && innerW > usedW {
			w = max(col.w, innerW-usedW)
		}
		lbl := fmt.Sprintf("%-*s", w, col.label)
		if col.right {
			lbl = fmt.Sprintf("%*s", w, col.label)
		}
		hdrText := rtx.Text(lbl).Bold().Fg(theme.Accent).NoWrap()
		ruleText := rtx.Text(strings.Repeat("─", w)).Fg(theme.BorderDim).NoWrap()
		if col.flex {
			hdrCells = append(hdrCells, rtx.Box(rtx.BoxProps{FlexGrow: 1, MinWidth: col.w, Overflow: rtx.OverflowClip}, hdrText))
			ruleCells = append(ruleCells, rtx.Box(rtx.BoxProps{FlexGrow: 1, MinWidth: col.w, Overflow: rtx.OverflowClip}, ruleText))
		} else {
			hdrCells = append(hdrCells, fixedTargetCell(w, hdrText))
			ruleCells = append(ruleCells, fixedTargetCell(w, ruleText))
		}
	}

	headerRow := rtx.Box(rtx.BoxProps{
		Direction: rtx.Row,
		Width:     rtx.Percent(100),
		Height:    rtx.Cells(1),
		Gap:       1,
		Bg:        theme.HeaderBg,
	}, hdrCells...)

	ruleRow := rtx.Box(rtx.BoxProps{
		Direction: rtx.Row,
		Width:     rtx.Percent(100),
		Height:    rtx.Cells(1),
		Gap:       1,
	}, ruleCells...)

	return headerRow, ruleRow
}

func targetsPane(c *rtx.C, p targetsPaneProps) rtx.Node {
	theme := rtx.UseContext(c, themeCtx)
	rtx.UseMouse(c, func(ev term.MouseEvent) {
		if ev.Action == term.MousePress && ev.Button == term.MouseLeft && p.OnFocus != nil {
			p.OnFocus()
		}
	})

	title := fmt.Sprintf("[1] MONITORED TARGETS (%d)", len(p.Results))
	if p.IssuesOnly {
		title = fmt.Sprintf("[1] ISSUES ONLY (%d/%d)", len(p.Results), p.TotalCount)
	}
	bColor := paneBorderColor(theme, p.Active)
	targetW := targetsTargetColWidth(p.InnerWidth)

	headerRow, ruleRow := renderTableHeaderAndRule(theme, p.InnerWidth, []tableColumn{
		{w: targetColStatusW, label: "ST"},
		{w: targetW, label: "TARGET"},
		{w: targetColProtoW, label: "PROTO"},
		{w: targetColStateW, label: "STATUS"},
		{w: targetColLatencyW, label: "LATENCY", right: true},
		{w: targetColWaveW, label: "WAVE"},
		{w: targetColUptimeW, label: "UP24H", right: true},
	})

	rows := []rtx.Node{headerRow, ruleRow}

	if len(p.Results) == 0 {
		if p.TotalCount == 0 {
			rows = append(rows, rtx.Text("  Waiting for initial agentless poll...").Fg(theme.Dim).NoWrap())
		} else {
			rows = append(rows, rtx.Text("  No targets match current filter.").Fg(theme.Dim).NoWrap())
		}
	} else {
		maxRows := max(1, p.MaxRows)
		startIdx := 0
		if p.Selected >= maxRows {
			startIdx = p.Selected - maxRows + 1
		}
		endIdx := min(len(p.Results), startIdx+maxRows)

		for i := startIdx; i < endIdx; i++ {
			idx := i
			r := p.Results[i]
			upStr := "  --  "
			if up, ok := p.Uptimes[r.TargetName]; ok {
				upStr = fmt.Sprintf("%5.1f%%", up)
			}
			spark := latencySamples(p.History[r.TargetName], targetColWaveW)
			if len(spark) == 0 {
				spark = []float64{r.LatencyMs}
			}
			rows = append(rows, rtx.ElKey(r.TargetName, targetRow, targetRowProps{
				Result:    r,
				Uptime:    upStr,
				Spark:     spark,
				TargetW:   targetW,
				Selected:  i == p.Selected,
				OnClick: func() {
					if p.OnFocus != nil {
						p.OnFocus()
					}
					if p.OnSelectIdx != nil {
						p.OnSelectIdx(idx)
					}
				},
			}))
		}
	}

	return rtx.Box(rtx.BoxProps{
		Direction:   rtx.Column,
		Width:       p.Width,
		Height:      p.Height,
		Border:      rtx.BorderRounded,
		BorderColor: bColor,
		BorderTitle: title,
		Bg:          theme.CardBg,
		Padding:     rtx.PadXY(1, 0),
		Overflow:    rtx.OverflowClip,
	}, rows...)
}

type targetRowProps struct {
	Result   collector.CheckResult
	Uptime   string
	Spark    []float64
	TargetW  int
	Selected bool
	OnClick  func()
}

func fixedTargetCell(w int, child rtx.Node) rtx.Node {
	return rtx.Box(rtx.BoxProps{Width: rtx.Cells(w), FlexShrink: rtx.FloatPtr(0)}, child)
}

func formatLatencyCell(ms float64) string {
	if ms >= 1000 {
		return fmt.Sprintf("%5.0fms", ms)
	}
	return fmt.Sprintf("%5.1fms", ms)
}

func targetRow(c *rtx.C, p targetRowProps) rtx.Node {
	theme := rtx.UseContext(c, themeCtx)
	rtx.UseMouse(c, func(ev term.MouseEvent) {
		if ev.Action == term.MousePress && ev.Button == term.MouseLeft && p.OnClick != nil {
			p.OnClick()
		}
	})

	r := p.Result
	glyph := statusGlyph(r.Status)
	if p.Selected {
		glyph = "▸"
	}
	targetW := max(10, p.TargetW)
	lat := formatLatencyCell(r.LatencyMs)
	statusTxt := statusLabel(r.Status)
	rowBg := rtx.DefaultColor
	nameFg := theme.Text
	if p.Selected {
		rowBg = theme.RowHi
	}

	return rtx.Box(rtx.BoxProps{
		Direction: rtx.Row,
		Width:     rtx.Percent(100),
		Height:    rtx.Cells(1),
		Gap:       1,
		Bg:        rowBg,
	},
		fixedTargetCell(targetColStatusW, rtx.Text(glyph+" ").Bold().Fg(statusColor(theme, r.Status)).NoWrap()),
		fixedTargetCell(targetW, rtx.Textf("%-*s", targetW, truncate(r.TargetName, targetW)).Bold().Fg(nameFg).NoWrap()),
		fixedTargetCell(targetColProtoW, rtx.Textf("%-*s", targetColProtoW, truncate(strings.ToLower(r.TargetType), targetColProtoW)).Fg(theme.Muted).NoWrap()),
		fixedTargetCell(targetColStateW, rtx.Textf("%-*s", targetColStateW, statusTxt).Bold().Fg(statusColor(theme, r.Status)).NoWrap()),
		fixedTargetCell(targetColLatencyW, rtx.Textf("%*s", targetColLatencyW, lat).Fg(latencyColor(theme, r.LatencyMs)).NoWrap()),
		fixedTargetCell(targetColWaveW, ui.Sparkline(p.Spark, theme.Accent)),
		fixedTargetCell(targetColUptimeW, rtx.Textf("%*s", targetColUptimeW, p.Uptime).Fg(theme.Primary).NoWrap()),
	)
}

type detailPaneProps struct {
	Selected       collector.CheckResult
	HasSel         bool
	Uptimes        map[string]float64
	History        map[string][]storage.CheckLog
	Cfg            config.Config
	ShowThresholds bool
	Active         bool
	Width          rtx.SizeValue
	Height         rtx.SizeValue
	OnFocus        func()
}

func detailPane(c *rtx.C, p detailPaneProps) rtx.Node {
	theme := rtx.UseContext(c, themeCtx)
	rtx.UseMouse(c, func(ev term.MouseEvent) {
		if ev.Action == term.MousePress && ev.Button == term.MouseLeft && p.OnFocus != nil {
			p.OnFocus()
		}
	})

	title := "[2] TARGET :: none"
	if p.HasSel {
		title = fmt.Sprintf("[2] TARGET :: %s", p.Selected.TargetName)
	}
	bColor := paneBorderColor(theme, p.Active)

	if !p.HasSel {
		return rtx.Box(rtx.BoxProps{
			Width:       p.Width,
			Height:      p.Height,
			Border:      rtx.BorderRounded,
			BorderColor: bColor,
			BorderTitle: title,
			Bg:          theme.CardBg,
			Padding:     rtx.PadXY(1, 0),
		}, rtx.Text("No target selected.").Fg(theme.Dim))
	}

	sel := p.Selected
	uptimeStr := "n/a"
	if up, exists := p.Uptimes[sel.TargetName]; exists {
		uptimeStr = fmt.Sprintf("%.2f%%", up)
	}

	hist := p.History[sel.TargetName]
	sparkVals := latencySamples(hist, 20)
	if len(sparkVals) == 0 {
		sparkVals = []float64{sel.LatencyMs}
	}
	minL, avgL, maxL := latencyStats(sparkVals)
	jitter := maxL - minL
	sigCode := "0x00 NOMINAL"
	sigColor := theme.Up
	if sel.Status == collector.StatusWarn {
		sigCode = "0x02 DEGRADED"
		sigColor = theme.Warn
	} else if sel.Status == collector.StatusDown {
		sigCode = "0xFF FAULT"
		sigColor = theme.Down
	}
	anomalyTxt := "NONE"
	anomalyColor := theme.Dim
	if len(sparkVals) >= 3 && avgL > 0 && sel.LatencyMs > avgL*2.0 && sel.LatencyMs > 5.0 {
		anomalyTxt = fmt.Sprintf("SPIKE %.1fx AVG", sel.LatencyMs/avgL)
		anomalyColor = theme.Warn
	}

	var rows []rtx.Node
	rows = append(rows,
		rtx.Box(rtx.BoxProps{Direction: rtx.Row, Gap: 1, Align: rtx.AlignCenter},
			rtx.Text("ENDPOINT:").Fg(theme.Dim).NoWrap(),
			rtx.Text(truncate(sel.Endpoint, 24)).Fg(theme.Accent).NoWrap(),
			rtx.Text(" SIG:").Fg(theme.Dim).NoWrap(),
			rtx.Text(sigCode).Bold().Fg(sigColor).NoWrap(),
			rtx.Text(" JITTER:").Fg(theme.Dim).NoWrap(),
			rtx.Textf("%.1fms", jitter).Fg(theme.Primary).NoWrap(),
		),
		rtx.Box(rtx.BoxProps{Direction: rtx.Row, Gap: 1},
			rtx.Text("LAST_HB:").Fg(theme.Dim).NoWrap(),
			rtx.Text(sel.Timestamp.UTC().Format("15:04:05Z")).Fg(theme.Muted).NoWrap(),
			rtx.Text(" UPTIME_24H:").Fg(theme.Dim).NoWrap(),
			rtx.Text(uptimeStr).Bold().Fg(theme.Primary).NoWrap(),
			rtx.Text(" ANOMALY:").Fg(theme.Dim).NoWrap(),
			rtx.Text(anomalyTxt).Bold().Fg(anomalyColor).NoWrap(),
		),
	)

	if p.ShowThresholds {
		th := targetThresholds(p.Cfg, sel.TargetName)
		rows = append(rows, rtx.Textf("THRESHOLDS :: CPU %.1f/%.1f  MEM %.0f%%/%.0f%%  DISK %.0f%%/%.0f%%",
			th.CPULoadWarn, th.CPULoadCrit, th.MemPctWarn, th.MemPctCrit, th.DiskPctWarn, th.DiskPctCrit,
		).Fg(theme.Accent).Truncate())
	}

	if sel.Error != "" {
		rows = append(rows, rtx.Text("ERROR: "+sel.Error).Bold().Fg(theme.Down).Truncate())
	}

	rows = append(rows, rtx.Box(rtx.BoxProps{Direction: rtx.Row, Gap: 2, Align: rtx.AlignCenter},
		rtx.Text("LATENCY TREND").Bold().Fg(theme.Accent).NoWrap(),
		ui.Sparkline(sparkVals, theme.Accent),
		rtx.Textf("cur:%.1fms avg:%.1fms max:%.1fms min:%.1fms", sel.LatencyMs, avgL, maxL, minL).Fg(theme.Muted).Truncate(),
	))

	gauges := buildMetricGauges(theme, sel)
	if len(gauges) > 0 {
		rows = append(rows, rtx.Box(rtx.BoxProps{Direction: rtx.Row, Gap: 2}, gauges...))
	}

	rows = append(rows,
		rtx.Textf("  %-18s %-12s %-10s %s", "METRIC / KEY", "VALUE", "LATENCY", "TREND").Bold().Fg(theme.Accent).Truncate(),
	)

	if len(sel.Metrics) > 0 {
		keys := make([]string, 0, len(sel.Metrics))
		for k := range sel.Metrics {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			valStr := formatMetricValue(k, sel.Metrics[k])
			metricVals := metricSamples(hist, k, sel.Metrics[k], 20)
			rows = append(rows, rtx.Box(rtx.BoxProps{Direction: rtx.Row},
				rtx.Textf("  %-18s %-12s %-10s ", truncate(k, 18), valStr, fmt.Sprintf("%.1fms", sel.LatencyMs)).Fg(theme.Primary).NoWrap(),
				ui.Sparkline(metricVals, theme.Primary),
			))
		}
	} else {
		rows = append(rows, rtx.Box(rtx.BoxProps{Direction: rtx.Row},
			rtx.Textf("  %-18s %-12s %-10s ", "reachability", statusLabel(sel.Status), fmt.Sprintf("%.1fms", sel.LatencyMs)).NoWrap(),
			rtx.Text(truncate(sel.Summary, 32)).Fg(theme.Muted).Truncate(),
		))
	}

	if len(sel.Details) > 0 {
		keys := make([]string, 0, len(sel.Details))
		for k := range sel.Details {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			rows = append(rows, rtx.Textf("  %-18s %s", truncate(k, 18), sel.Details[k]).Fg(theme.Muted).Truncate())
		}
	}

	return rtx.Box(rtx.BoxProps{
		Direction:   rtx.Column,
		Width:       p.Width,
		Height:      p.Height,
		Border:      rtx.BorderRounded,
		BorderColor: bColor,
		BorderTitle: title,
		Bg:          theme.CardBg,
		Padding:     rtx.PadXY(1, 0),
		Overflow:    rtx.OverflowClip,
	}, rows...)
}

func buildMetricGauges(theme Theme, sel collector.CheckResult) []rtx.Node {
	var gauges []rtx.Node
	addPctGauge := func(label, metricKey string, warnAt, critAt float64) {
		v, ok := sel.Metrics[metricKey]
		if !ok {
			return
		}
		col := theme.Up
		if v >= critAt {
			col = theme.Down
		} else if v >= warnAt {
			col = theme.Warn
		}
		gauges = append(gauges, ui.ProgressBar(ui.ProgressBarProps{
			Label:   label,
			Value:   v / 100.0,
			Width:   10,
			Color:   col,
			TrackFg: theme.BorderDim,
		}))
	}

	if load, ok := sel.Metrics["load_1m"]; ok {
		col := theme.Up
		if load >= 8.0 {
			col = theme.Down
		} else if load >= 4.0 {
			col = theme.Warn
		}
		gauges = append(gauges, ui.ProgressBar(ui.ProgressBarProps{
			Label:   fmt.Sprintf("LOAD(%.2f)", load),
			Value:   min(1.0, load/8.0),
			Width:   8,
			Color:   col,
			TrackFg: theme.BorderDim,
		}))
	}
	addPctGauge("RAM", "mem_used_pct", 85, 95)
	addPctGauge("DISK", "disk_used_pct", 85, 95)
	if tc, ok := sel.Metrics["temp_c"]; ok {
		gauges = append(gauges, ui.ProgressBar(ui.ProgressBarProps{
			Label:   fmt.Sprintf("TEMP(%.1f°C)", tc),
			Value:   min(1.0, max(0.0, tc/100.0)),
			Width:   8,
			Color:   tempColor(theme, tc),
			TrackFg: theme.BorderDim,
		}))
	}
	addPctGauge("LOSS", "packet_loss_pct", 5, 25)
	return gauges
}

const (
	streamColTimeW   = 8
	streamColTargetW = 13
	streamColProtoW  = 5
	streamColStateW  = 8
	streamColLatW    = 7
	streamColSevW    = 8
	streamColRuleW   = 10
)

type streamPaneProps struct {
	State      dashboardState
	Active     bool
	Width      rtx.SizeValue
	Height     rtx.SizeValue
	InnerWidth int
	MaxRows    int
	OnFocus    func()
	OnScroll   func(int)
	OnSetMode  func(streamMode)
}

func streamPane(c *rtx.C, p streamPaneProps) rtx.Node {
	theme := rtx.UseContext(c, themeCtx)
	rtx.UseMouse(c, func(ev term.MouseEvent) {
		if ev.Action == term.MousePress && ev.Button == term.MouseLeft && p.OnFocus != nil {
			p.OnFocus()
		} else if ev.Action == term.MouseScroll && p.OnScroll != nil {
			if ev.Button == term.MouseWheelUp {
				p.OnScroll(1)
			} else if ev.Button == term.MouseWheelDown {
				p.OnScroll(-1)
			}
		}
	})

	scope := "ALL"
	if p.State.pinnedTarget != "" {
		scope = p.State.pinnedTarget
	}
	title := fmt.Sprintf("[3] TELEMETRY STREAM (%s)", scope)
	if p.State.streamMode == modeAlerts {
		title = "[3] ALERT EVENT LOG"
	}
	bColor := paneBorderColor(theme, p.Active)

	tabChip := func(label string, m streamMode) rtx.Node {
		return rtx.El(streamModeTab, streamModeTabProps{
			Label:  label,
			Active: p.State.streamMode == m,
			OnClick: func() {
				if p.OnFocus != nil {
					p.OnFocus()
				}
				if p.OnSetMode != nil {
					p.OnSetMode(m)
				}
			},
		})
	}

	var rows []rtx.Node
	tableRowsMax := max(1, p.MaxRows-1)

	if p.State.streamMode == modeAlerts {
		rows = append(rows, rtx.Box(rtx.BoxProps{Direction: rtx.Row, Gap: 1, Align: rtx.AlignCenter},
			tabChip("LOG", modeLog),
			tabChip("JSON", modeJSON),
			tabChip("HEX", modeHex),
			tabChip("ALERTS", modeAlerts),
			rtx.Textf("• Events: %d • Scroll: %d", len(p.State.alerts), p.State.streamScroll).Fg(theme.Dim).Truncate(),
		))
		hdrRow, ruleRow := renderTableHeaderAndRule(theme, p.InnerWidth, []tableColumn{
			{w: streamColTimeW, label: "TIME"},
			{w: streamColTargetW, label: "TARGET"},
			{w: streamColSevW, label: "SEVERITY"},
			{w: streamColRuleW, label: "RULE"},
			{w: 12, label: "MESSAGE", flex: true},
		})
		rows = append(rows, hdrRow, ruleRow)

		if len(p.State.alerts) == 0 {
			rows = append(rows, rtx.Text("No alert events recorded yet.").Fg(theme.Dim).NoWrap())
		} else {
			start := min(p.State.streamScroll, max(0, len(p.State.alerts)-1))
			end := min(len(p.State.alerts), start+tableRowsMax)
			for i, al := range p.State.alerts[start:end] {
				sev := strings.ToUpper(al.Severity)
				col := theme.Up
				switch al.Severity {
				case string(alert.SeverityCritical):
					col = theme.Down
				case string(alert.SeverityWarning):
					col = theme.Warn
				}
				rowBg := rtx.DefaultColor
				if i%2 == 1 {
					rowBg = theme.HeaderBg
				}
				rows = append(rows, rtx.Box(rtx.BoxProps{
					Direction: rtx.Row,
					Gap:       1,
					Width:     rtx.Percent(100),
					Height:    rtx.Cells(1),
					Bg:        rowBg,
				},
					fixedTargetCell(streamColTimeW, rtx.Text(al.Timestamp.UTC().Format("15:04:05")).Fg(theme.Dim).NoWrap()),
					fixedTargetCell(streamColTargetW, rtx.Textf("%-*s", streamColTargetW, truncate(al.TargetName, streamColTargetW)).Bold().Fg(theme.Accent).NoWrap()),
					fixedTargetCell(streamColSevW, rtx.Textf("%-*s", streamColSevW, truncate(sev, streamColSevW)).Bold().Fg(col).NoWrap()),
					fixedTargetCell(streamColRuleW, rtx.Textf("%-*s", streamColRuleW, truncate(al.Rule, streamColRuleW)).Fg(theme.Muted).NoWrap()),
					rtx.Box(rtx.BoxProps{FlexGrow: 1, MinWidth: 10, Overflow: rtx.OverflowClip},
						rtx.Text(al.Message).Fg(col).Truncate(),
					),
				))
			}
		}
		return rtx.Box(rtx.BoxProps{
			Direction:   rtx.Column,
			Width:       p.Width,
			Height:      p.Height,
			Border:      rtx.BorderRounded,
			BorderColor: bColor,
			BorderTitle: title,
			Bg:          theme.CardBg,
			Padding:     rtx.PadXY(1, 0),
			Overflow:    rtx.OverflowClip,
		}, rows...)
	}

	events := filterStreamEvents(p.State.stream, p.State.pinnedTarget, p.State.filterText)
	rows = append(rows, rtx.Box(rtx.BoxProps{Direction: rtx.Row, Gap: 1, Align: rtx.AlignCenter},
		tabChip("LOG", modeLog),
		tabChip("JSON", modeJSON),
		tabChip("HEX", modeHex),
		tabChip("ALERTS", modeAlerts),
		rtx.Textf("• Events: %d • Scroll: %d", len(events), p.State.streamScroll).Fg(theme.Dim).Truncate(),
	))

	if p.State.streamMode == modeLog {
		hdrRow, ruleRow := renderTableHeaderAndRule(theme, p.InnerWidth, []tableColumn{
			{w: streamColTimeW, label: "TIME"},
			{w: streamColTargetW, label: "TARGET"},
			{w: streamColProtoW, label: "PROTO"},
			{w: streamColStateW, label: "STATUS"},
			{w: streamColLatW, label: "LATENCY", right: true},
			{w: 12, label: "DETAIL", flex: true},
		})
		rows = append(rows, hdrRow, ruleRow)
	} else if p.State.streamMode == modeHex {
		hdrRow, ruleRow := renderTableHeaderAndRule(theme, p.InnerWidth, []tableColumn{
			{w: 6, label: "OFFSET"},
			{w: 1, label: "|"},
			{w: 19, label: "FL FRAME[0..5]"},
			{w: 1, label: "|"},
			{w: 12, label: "TARGET"},
			{w: 4, label: "TYPE"},
			{w: 8, label: "LATENCY", right: true},
			{w: 1, label: "|"},
			{w: 10, label: "PAYLOAD", flex: true},
		})
		rows = append(rows, hdrRow, ruleRow)
	}

	if len(events) == 0 {
		rows = append(rows, rtx.Text("Awaiting telemetry frames...").Fg(theme.Dim).NoWrap())
	} else {
		rowLimit := tableRowsMax
		if p.State.streamMode == modeJSON {
			rowLimit = max(1, p.MaxRows)
		}
		total := len(events)
		startOffset := min(p.State.streamScroll, max(0, total-1))
		count := 0
		for idx := total - 1 - startOffset; idx >= 0 && count < rowLimit; idx-- {
			ev := events[idx]
			rowIdx := count
			count++
			if p.State.streamMode == modeJSON {
				frame := buildStreamJSONFrame(ev)
				b, _ := json.Marshal(frame)
				rows = append(rows, rtx.Text(string(b)).Fg(theme.Accent).Truncate())
				continue
			}
			if p.State.streamMode == modeHex {
				rows = append(rows, rtx.Text(formatHexPacketLine(idx, ev)).Fg(statusColor(theme, ev.Status)).Truncate())
				continue
			}

			detail := ev.Summary
			detailColor := theme.Muted
			if ev.Error != "" {
				detail = "ERR: " + ev.Error
				detailColor = theme.Down
			}
			rowBg := rtx.DefaultColor
			if rowIdx%2 == 1 {
				rowBg = theme.HeaderBg
			}

			rows = append(rows, rtx.Box(rtx.BoxProps{
				Direction: rtx.Row,
				Gap:       1,
				Width:     rtx.Percent(100),
				Height:    rtx.Cells(1),
				Bg:        rowBg,
			},
				fixedTargetCell(streamColTimeW, rtx.Text(ev.Timestamp.UTC().Format("15:04:05")).Fg(theme.Dim).NoWrap()),
				fixedTargetCell(streamColTargetW, rtx.Textf("%-*s", streamColTargetW, truncate(ev.TargetName, streamColTargetW)).Bold().Fg(theme.Accent).NoWrap()),
				fixedTargetCell(streamColProtoW, rtx.Textf("%-*s", streamColProtoW, truncate(strings.ToLower(ev.TargetType), streamColProtoW)).Fg(theme.Muted).NoWrap()),
				fixedTargetCell(streamColStateW, rtx.Textf("%-*s", streamColStateW, statusLabel(ev.Status)).Bold().Fg(statusColor(theme, ev.Status)).NoWrap()),
				fixedTargetCell(streamColLatW, rtx.Textf("%*s", streamColLatW, formatLatencyCell(ev.LatencyMs)).Fg(latencyColor(theme, ev.LatencyMs)).NoWrap()),
				rtx.Box(rtx.BoxProps{FlexGrow: 1, MinWidth: 10, Overflow: rtx.OverflowClip},
					rtx.Text(detail).Fg(detailColor).Truncate(),
				),
			))
		}
	}

	return rtx.Box(rtx.BoxProps{
		Direction:   rtx.Column,
		Width:       p.Width,
		Height:      p.Height,
		Border:      rtx.BorderRounded,
		BorderColor: bColor,
		BorderTitle: title,
		Bg:          theme.CardBg,
		Padding:     rtx.PadXY(1, 0),
		Overflow:    rtx.OverflowClip,
	}, rows...)
}

type streamModeTabProps struct {
	Label   string
	Active  bool
	OnClick func()
}

func streamModeTab(c *rtx.C, p streamModeTabProps) rtx.Node {
	theme := rtx.UseContext(c, themeCtx)
	rtx.UseMouse(c, func(ev term.MouseEvent) {
		if ev.Action == term.MousePress && ev.Button == term.MouseLeft && p.OnClick != nil {
			p.OnClick()
		}
	})
	if p.Active {
		return ui.Badge(p.Label, theme.Accent, rtx.Black)
	}
	return rtx.Text("[" + p.Label + "]").Fg(theme.Dim).NoWrap()
}

type inspectorBodyProps struct {
	Result  collector.CheckResult
	History []storage.CheckLog
	Uptime  float64
	HasUp   bool
}

func inspectorModalBody(c *rtx.C, p inspectorBodyProps) rtx.Node {
	theme := rtx.UseContext(c, themeCtx)
	r := p.Result
	uptimeTxt := "n/a"
	if p.HasUp {
		uptimeTxt = fmt.Sprintf("%.2f%%", p.Uptime)
	}
	sparkVals := latencySamples(p.History, 32)
	if len(sparkVals) == 0 {
		sparkVals = []float64{r.LatencyMs}
	}
	rawJSON, _ := json.Marshal(buildStreamJSONFrame(r))

	var histNodes []rtx.Node
	if len(p.History) == 0 {
		histNodes = append(histNodes, rtx.Text("  No SQLite check history recorded for this target yet.").Fg(theme.Dim).NoWrap())
	} else {
		limit := min(6, len(p.History))
		for _, log := range p.History[:limit] {
			histNodes = append(histNodes, rtx.Textf("  %s  %-8s  %6.1fms  %s",
				log.Timestamp.UTC().Format("15:04:05"),
				statusLabel(log.Status),
				log.LatencyMs,
				truncate(log.Summary, 42),
			).Fg(statusColor(theme, log.Status)).Truncate())
		}
	}

	return rtx.Box(rtx.BoxProps{Direction: rtx.Column, Width: rtx.Percent(100), Gap: 1},
		rtx.Box(rtx.BoxProps{Direction: rtx.Row, Gap: 2, Align: rtx.AlignCenter},
			ui.Badge(statusLabel(r.Status), statusColor(theme, r.Status), rtx.Black),
			rtx.Textf("Endpoint: %s", r.Endpoint).Fg(theme.Accent).NoWrap(),
			rtx.Textf("Proto: %s", strings.ToUpper(r.TargetType)).Fg(theme.Primary).NoWrap(),
			rtx.Textf("24h Uptime: %s", uptimeTxt).Bold().Fg(theme.Up).NoWrap(),
		),
		rtx.Box(rtx.BoxProps{Direction: rtx.Column},
			rtx.Box(rtx.BoxProps{Direction: rtx.Row, Gap: 2, Align: rtx.AlignCenter},
				rtx.Text("LATENCY WAVEFORM").Bold().Fg(theme.Text).NoWrap(),
				rtx.Textf("Current: %.2fms", r.LatencyMs).Fg(theme.Accent).NoWrap(),
			),
			rtx.El(waveformGraph, waveformGraphProps{
				Values: sparkVals,
				Width:  44,
				Height: 2,
				PeakFg: theme.Up,
				MidFg:  theme.Primary,
				BaseFg: theme.BorderAct,
				DimFg:  theme.Dim,
			}),
		),
		rtx.When(r.Error != "", rtx.Text("Last Error: "+r.Error).Bold().Fg(theme.Down).Truncate()),
		rtx.Box(rtx.BoxProps{Direction: rtx.Column},
			rtx.Text("RECENT CHECK TIMELINE").Bold().Fg(theme.Accent).NoWrap(),
			rtx.Fragment(histNodes...),
		),
		rtx.Box(rtx.BoxProps{Direction: rtx.Column},
			rtx.Text("LATEST JSON PAYLOAD").Bold().Fg(theme.Accent).NoWrap(),
			rtx.Text(string(rawJSON)).Fg(theme.Muted).Truncate(),
		),
		rtx.Text("Press [i] or [Esc] to close inspector").Fg(theme.Dim).NoWrap(),
	)
}

func filterCheckResults(results []collector.CheckResult, filterText string, issuesOnly bool) []collector.CheckResult {
	q := strings.ToLower(strings.TrimSpace(filterText))
	if q == "" && !issuesOnly {
		return results
	}
	out := make([]collector.CheckResult, 0, len(results))
	for _, r := range results {
		if issuesOnly && r.Status == collector.StatusUp {
			continue
		}
		if q == "" || matchesQuery(r, q) {
			out = append(out, r)
		}
	}
	return out
}

func filterStreamEvents(stream []collector.CheckResult, pinnedTarget, filterText string) []collector.CheckResult {
	q := strings.ToLower(strings.TrimSpace(filterText))
	out := make([]collector.CheckResult, 0, len(stream))
	for _, r := range stream {
		if pinnedTarget != "" && r.TargetName != pinnedTarget {
			continue
		}
		if q != "" && !matchesQuery(r, q) {
			continue
		}
		out = append(out, r)
	}
	return out
}

func selectedFromState(s dashboardState) (collector.CheckResult, bool) {
	list := visibleTargets(s)
	if len(list) == 0 || s.selected < 0 || s.selected >= len(list) {
		return collector.CheckResult{}, false
	}
	return list[s.selected], true
}

func latencySamples(hist []storage.CheckLog, width int) []float64 {
	if len(hist) == 0 {
		return nil
	}
	n := min(width, len(hist))
	vals := make([]float64, n)
	for i := 0; i < n; i++ {
		vals[i] = hist[n-1-i].LatencyMs
	}
	return vals
}

// metricSamples extracts up to width chronological samples for a specific metric key from newest-first history.
func metricSamples(hist []storage.CheckLog, key string, fallback float64, width int) []float64 {
	if width <= 0 {
		return nil
	}
	rev := make([]float64, 0, min(width, len(hist)))
	for _, entry := range hist {
		v, ok := entry.Metrics[key]
		if !ok {
			continue
		}
		rev = append(rev, v)
		if len(rev) >= width {
			break
		}
	}
	if len(rev) == 0 {
		return []float64{fallback}
	}
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev
}

func checkResultToLog(r collector.CheckResult) storage.CheckLog {
	return storage.CheckLog{
		Timestamp:  r.Timestamp,
		TargetName: r.TargetName,
		TargetType: r.TargetType,
		Endpoint:   r.Endpoint,
		Status:     r.Status,
		LatencyMs:  r.LatencyMs,
		Summary:    r.Summary,
		Error:      r.Error,
		Metrics:    r.Metrics,
		Details:    r.Details,
	}
}

func latencyStats(vals []float64) (minV, avgV, maxV float64) {
	if len(vals) == 0 {
		return 0, 0, 0
	}
	minV, maxV = vals[0], vals[0]
	sum := 0.0
	for _, v := range vals {
		sum += v
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}
	return minV, sum / float64(len(vals)), maxV
}

func matchesQuery(r collector.CheckResult, q string) bool {
	if strings.Contains(strings.ToLower(r.TargetName), q) ||
		strings.Contains(strings.ToLower(r.TargetType), q) ||
		strings.Contains(strings.ToLower(r.Endpoint), q) ||
		strings.Contains(strings.ToLower(r.Summary), q) {
		return true
	}
	for k, v := range r.Tags {
		if strings.Contains(strings.ToLower(k+"="+v), q) {
			return true
		}
	}
	return false
}

func paneBorderColor(theme Theme, active bool) rtx.Color {
	if active {
		return theme.BorderAct
	}
	return theme.BorderDim
}

func statusLabel(s collector.Status) string {
	switch s {
	case collector.StatusUp:
		return "ONLINE"
	case collector.StatusWarn:
		return "DEGRADED"
	default:
		return "OFFLINE"
	}
}

func statusGlyph(s collector.Status) string {
	switch s {
	case collector.StatusUp:
		return "●"
	case collector.StatusWarn:
		return "▲"
	default:
		return "✖"
	}
}

func statusColor(theme Theme, s collector.Status) rtx.Color {
	switch s {
	case collector.StatusUp:
		return theme.Up
	case collector.StatusWarn:
		return theme.Warn
	default:
		return theme.Down
	}
}

func latencyColor(theme Theme, ms float64) rtx.Color {
	switch {
	case ms >= 150:
		return theme.Down
	case ms >= 50:
		return theme.Warn
	default:
		return theme.Muted
	}
}

func tempColor(theme Theme, c float64) rtx.Color {
	switch {
	case c >= 82:
		return theme.Down
	case c >= 65:
		return theme.Warn
	default:
		return theme.Up
	}
}

func formatMetricValue(key string, val float64) string {
	switch {
	case strings.HasSuffix(key, "_pct"):
		return fmt.Sprintf("%.1f%%", val)
	case key == "temp_c":
		return fmt.Sprintf("%.1f°C", val)
	case key == "uptime_sec":
		return fmt.Sprintf("%.0fs", val)
	case key == "http_status":
		return fmt.Sprintf("%.0f", val)
	case key == "tls_days_left":
		return fmt.Sprintf("%.1fd", val)
	default:
		return fmt.Sprintf("%.2f", val)
	}
}

func truncate(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	if maxLen <= 3 {
		return string(runes[:maxLen])
	}
	return string(runes[:maxLen-3]) + "..."
}

func statusMatrixGlyph(s collector.Status) string {
	switch s {
	case collector.StatusUp:
		return "■"
	case collector.StatusWarn:
		return "▲"
	default:
		return "✖"
	}
}

func targetThresholds(cfg config.Config, targetName string) config.ThresholdConfig {
	if cfg.Host.IsEnabled() && cfg.Host.Name == targetName {
		return cfg.Host.Thresholds
	}
	for _, t := range cfg.Targets {
		if t.Name == targetName {
			return t.Thresholds
		}
	}
	return config.ThresholdConfig{}
}

func formatHexPacketLine(seq int, ev collector.CheckResult) string {
	code := byte(0x00)
	if ev.Status == collector.StatusWarn {
		code = 0x02
	} else if ev.Status == collector.StatusDown {
		code = 0xFF
	}
	protoTag := strings.ToUpper(ev.TargetType)
	if len(protoTag) > 4 {
		protoTag = protoTag[:4]
	}
	var hexPart strings.Builder
	for i := 0; i < 4; i++ {
		if i < len(ev.TargetName) {
			fmt.Fprintf(&hexPart, "%02X ", ev.TargetName[i])
		} else {
			hexPart.WriteString("00 ")
		}
	}
	latUnits := uint16(min(65535, max(0, int(ev.LatencyMs*10))))
	return fmt.Sprintf("0x%04X | %02X %s%04X | %-12s %-4s %6.1fms | %s",
		seq&0xFFFF, code, hexPart.String(), latUnits,
		truncate(ev.TargetName, 12), protoTag, ev.LatencyMs, ev.Summary)
}
