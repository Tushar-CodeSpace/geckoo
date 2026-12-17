package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/Tushar-CodeSpace/geckoo/internal/alert"
	"github.com/Tushar-CodeSpace/geckoo/internal/collector"
	"github.com/Tushar-CodeSpace/geckoo/internal/config"
	"github.com/Tushar-CodeSpace/geckoo/internal/storage"
	"github.com/Tushar-CodeSpace/geckoo/internal/tui"
)

var (
	version = "0.1.0"
	commit  = "dev"
)

func main() {
	var (
		cfgPath       = flag.String("config", "config.yml", "Path to YAML configuration file")
		once          = flag.Bool("once", false, "Run a single check cycle, print results, and exit")
		noTUI         = flag.Bool("no-tui", false, "Disable interactive TUI and stream check logs to stdout")
		jsonOut       = flag.Bool("json", false, "Output results as JSON (for --once, --no-tui, --history, --alerts)")
		history       = flag.Bool("history", false, "Show recent check logs from SQLite and exit")
		historyTarget = flag.String("target", "", "Filter --history output by target name")
		alertsFlag    = flag.Bool("alerts", false, "Show recent alert events from SQLite and exit")
		limit         = flag.Int("limit", 30, "Maximum rows to display with --history or --alerts")
		validateOnly  = flag.Bool("validate", false, "Validate configuration file and exit")
		showVersion   = flag.Bool("version", false, "Print version information and exit")
	)
	flag.Parse()

	configFlagSet := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "config" {
			configFlagSet = true
		}
	})

	if *showVersion {
		fmt.Printf("geckoo %s (%s)\n", version, commit)
		return
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		if !configFlagSet && errors.Is(err, os.ErrNotExist) && !*validateOnly {
			cfg = config.DefaultConfig()
		} else {
			log.Fatalf("[geckoo] config error: %v", err)
		}
	}

	if *validateOnly {
		fmt.Printf("Configuration %q is valid (%d target(s), local host enabled=%v).\n",
			*cfgPath, len(cfg.Targets), cfg.Host.IsEnabled())
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var store *storage.Store
	if cfg.Storage.IsEnabled() {
		store, err = storage.Open(cfg.Storage.Path)
		if err != nil {
			log.Fatalf("[geckoo] sqlite open error: %v", err)
		}
		defer store.Close()

		if _, err := store.Prune(ctx, cfg.Storage.RetentionDays); err != nil {
			log.Printf("[geckoo] warning: prune failed: %v", err)
		}
	}

	if *history {
		if store == nil {
			log.Fatal("[geckoo] storage is disabled in config; cannot read history")
		}
		if err := printHistory(ctx, store, *historyTarget, *limit, *jsonOut); err != nil {
			log.Fatalf("[geckoo] read history: %v", err)
		}
		return
	}

	if *alertsFlag {
		if store == nil {
			log.Fatal("[geckoo] storage is disabled in config; cannot read alerts")
		}
		if err := printAlerts(ctx, store, *limit, *jsonOut); err != nil {
			log.Fatalf("[geckoo] read alerts: %v", err)
		}
		return
	}

	runner := collector.NewRunner(cfg)
	defer runner.Close()
	alertEng := alert.NewEngine(cfg, nil)

	if *once {
		results := executeCycle(ctx, runner, alertEng, store)
		printCycle(results, *jsonOut)
		for _, r := range results {
			if r.Status == collector.StatusDown {
				os.Exit(2)
			}
		}
		return
	}

	if *noTUI || !isInteractiveTerminal() {
		runHeadless(ctx, cfg, runner, alertEng, store, *jsonOut)
		return
	}

	if err := tui.Run(ctx, cfg, version, runner, alertEng, store); err != nil {
		log.Fatalf("[geckoo] tui error: %v", err)
	}
}

func executeCycle(ctx context.Context, runner *collector.Runner, alertEng *alert.Engine, store *storage.Store) []collector.CheckResult {
	results := runner.RunAll(ctx)
	fired := alertEng.Evaluate(ctx, results)

	if store != nil {
		if err := store.SaveResults(ctx, results); err != nil {
			log.Printf("[geckoo] sqlite save error: %v", err)
		}
		for _, evt := range fired {
			if err := store.SaveAlert(ctx, storage.AlertRecord{
				Timestamp:  evt.Timestamp,
				TargetName: evt.TargetName,
				Severity:   string(evt.Severity),
				Rule:       evt.Rule,
				Message:    evt.Message,
				Delivered:  evt.Delivered,
			}); err != nil {
				log.Printf("[geckoo] sqlite save alert error: %v", err)
			}
		}
	}

	for _, evt := range fired {
		log.Printf("[alert:%s] %s — %s", strings.ToUpper(string(evt.Severity)), evt.TargetName, evt.Message)
	}
	return results
}

func runHeadless(ctx context.Context, cfg config.Config, runner *collector.Runner, alertEng *alert.Engine, store *storage.Store, jsonOut bool) {
	if !jsonOut {
		fmt.Printf("[geckoo] headless mode started | interval=%ds | targets=%d\n",
			cfg.PollIntervalSeconds, len(cfg.Targets))
	}

	results := executeCycle(ctx, runner, alertEng, store)
	printCycle(results, jsonOut)

	ticker := time.NewTicker(time.Duration(cfg.PollIntervalSeconds) * time.Second)
	defer ticker.Stop()

	pruneTicker := time.NewTicker(6 * time.Hour)
	defer pruneTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			results := executeCycle(ctx, runner, alertEng, store)
			printCycle(results, jsonOut)
		case <-pruneTicker.C:
			if store != nil {
				_, _ = store.Prune(ctx, cfg.Storage.RetentionDays)
			}
		}
	}
}

func printCycle(results []collector.CheckResult, jsonOut bool) {
	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		_ = enc.Encode(results)
		return
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(w, "TIME\tTARGET\tTYPE\tSTATUS\tENDPOINT\tLATENCY\tSUMMARY")
	for _, r := range results {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%.1fms\t%s\n",
			r.Timestamp.Local().Format("15:04:05"),
			r.TargetName,
			strings.ToUpper(r.TargetType),
			strings.ToUpper(string(r.Status)),
			r.Endpoint,
			r.LatencyMs,
			r.Summary,
		)
	}
	_ = w.Flush()
	fmt.Println()
}

func printHistory(ctx context.Context, store *storage.Store, target string, limit int, jsonOut bool) error {
	logs, err := store.RecentChecks(ctx, target, limit)
	if err != nil {
		return err
	}
	if jsonOut {
		return json.NewEncoder(os.Stdout).Encode(logs)
	}
	if len(logs) == 0 {
		fmt.Println("No check history recorded yet.")
		return nil
	}

	if target != "" {
		stats, err := store.TargetStats(ctx, target, time.Now().UTC().Add(-24*time.Hour))
		if err == nil && stats.TotalChecks > 0 {
			fmt.Printf("24h Summary for %s: %.2f%% uptime (%d/%d up) | avg %.1fms | max %.1fms\n\n",
				target, stats.UptimePct, stats.UpChecks, stats.TotalChecks, stats.AvgLatencyMs, stats.MaxLatencyMs)
		}
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(w, "TIMESTAMP\tTARGET\tTYPE\tSTATUS\tLATENCY\tSUMMARY")
	for _, l := range logs {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%.1fms\t%s\n",
			l.Timestamp.Local().Format("2006-01-02 15:04:05"),
			l.TargetName,
			strings.ToUpper(l.TargetType),
			strings.ToUpper(string(l.Status)),
			l.LatencyMs,
			l.Summary,
		)
	}
	return w.Flush()
}

func printAlerts(ctx context.Context, store *storage.Store, limit int, jsonOut bool) error {
	alerts, err := store.RecentAlerts(ctx, limit)
	if err != nil {
		return err
	}
	if jsonOut {
		return json.NewEncoder(os.Stdout).Encode(alerts)
	}
	if len(alerts) == 0 {
		fmt.Println("No alert events recorded yet.")
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(w, "TIMESTAMP\tSEVERITY\tTARGET\tRULE\tDELIVERED\tMESSAGE")
	for _, a := range alerts {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%v\t%s\n",
			a.Timestamp.Local().Format("2006-01-02 15:04:05"),
			strings.ToUpper(a.Severity),
			a.TargetName,
			a.Rule,
			a.Delivered,
			a.Message,
		)
	}
	return w.Flush()
}

func isInteractiveTerminal() bool {
	info, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}
