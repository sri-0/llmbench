package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/sri/llmbench/internal/bench"
	"github.com/sri/llmbench/internal/config"
	"github.com/sri/llmbench/internal/export"
	"github.com/sri/llmbench/internal/runner"
	"github.com/sri/llmbench/internal/tui"
)

var (
	flagConfig         string
	flagBench          string
	flagBenchDir       string
	flagModels         []string
	flagRuns           int
	flagConcurrency    int
	flagTimeout        int
	flagVersion        string
	flagOutDir         string
	flagNoTUI          bool
	flagNonInteractive bool
)

var runCmd = &cobra.Command{
	Use:   "run",
	Short: "Run a benchmark suite against configured models",
	RunE:  runBench,
}

func init() {
	runCmd.Flags().StringVarP(&flagConfig, "config", "c", "config.yaml", "path to config.yaml")
	runCmd.Flags().StringVarP(&flagBench, "bench", "b", "", "path to a single benchmark YAML")
	runCmd.Flags().StringVar(&flagBenchDir, "bench-dir", "benchmarks", "directory of benchmark YAMLs (when --bench not set)")
	runCmd.Flags().StringSliceVarP(&flagModels, "model", "m", nil, "filter to specific model names (repeatable; default = all configured)")
	runCmd.Flags().IntVarP(&flagRuns, "runs", "r", 0, "runs per (test, model). 0 = use config default")
	runCmd.Flags().IntVar(&flagConcurrency, "concurrency", 0, "max concurrent in-flight requests. 0 = config default")
	runCmd.Flags().IntVar(&flagTimeout, "timeout", 0, "per-request timeout in seconds. 0 = config default")
	runCmd.Flags().StringVarP(&flagVersion, "version", "v", "", "version label for the output directory")
	runCmd.Flags().StringVarP(&flagOutDir, "output", "o", "", "output directory. 0 = config default (./results)")
	runCmd.Flags().BoolVar(&flagNoTUI, "no-tui", false, "disable bubbletea TUI; print plain log lines instead")
	runCmd.Flags().BoolVar(&flagNonInteractive, "non-interactive", false, "skip interactive selection; run every loaded suite × every configured model")

	rootCmd.AddCommand(runCmd)
}

func runBench(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load(flagConfig)
	if err != nil {
		return err
	}

	suites, err := resolveSuites(cfg)
	if err != nil {
		return err
	}

	models := cfg.Models
	if len(flagModels) > 0 {
		filt, err := filterModels(cfg.Models, flagModels)
		if err != nil {
			return err
		}
		models = filt
	}

	// Interactive selection — only when TUI is enabled and the user hasn't
	// pre-narrowed the scope via flags or --non-interactive.
	interactive := !flagNoTUI && !flagNonInteractive
	if interactive && flagBench == "" {
		picked, err := pickSuites(suites)
		if errors.Is(err, tui.ErrCancelled) {
			fmt.Println("cancelled")
			return nil
		}
		if err != nil {
			return err
		}
		suites = picked
	}
	if interactive && len(flagModels) == 0 {
		picked, err := pickModels(models)
		if errors.Is(err, tui.ErrCancelled) {
			fmt.Println("cancelled")
			return nil
		}
		if err != nil {
			return err
		}
		models = picked
	}
	if len(suites) == 0 {
		return fmt.Errorf("no benchmarks selected")
	}
	if len(models) == 0 {
		return fmt.Errorf("no models selected")
	}

	runs := flagRuns
	if runs == 0 {
		runs = cfg.Defaults.RunsPerTest
	}
	conc := flagConcurrency
	if conc == 0 {
		conc = cfg.Defaults.Concurrency
	}
	timeoutSec := flagTimeout
	if timeoutSec == 0 {
		timeoutSec = cfg.Defaults.TimeoutSeconds
	}
	outDir := flagOutDir
	if outDir == "" {
		outDir = cfg.Defaults.OutputDir
	}

	// Verify API key resolves before kicking off
	for _, m := range models {
		if cfg.ResolveAPIKey(m) == "" {
			fmt.Fprintf(os.Stderr,
				"warning: no API key resolved for model %q. Set api_key/api_key_env in config or env (default: OPENAI_API_KEY).\n",
				m.Name)
		}
	}

	ctx, cancel := context.WithCancel(cmd.Context())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		fmt.Fprintln(os.Stderr, "\nreceived interrupt, cancelling...")
		cancel()
	}()

	for _, suite := range suites {
		fmt.Printf("➜ running suite: %s (%s) — %d test(s) × %d model(s) × %d run(s)\n",
			suite.Name, suite.ID(), len(suite.Tests), len(models), runs)
		startedAt := time.Now()

		opts := runner.RunOptions{
			Suite:       suite,
			Models:      models,
			Cfg:         cfg,
			RunsPerTest: runs,
			Concurrency: conc,
			Timeout:     time.Duration(timeoutSec) * time.Second,
		}

		events, finalCh := runner.Run(ctx, opts)

		var results []runner.Result
		if flagNoTUI {
			results = drainPlain(events, finalCh)
		} else {
			r, err := tui.Run(ctx, events, finalCh)
			if err != nil {
				return fmt.Errorf("tui: %w", err)
			}
			results = r
		}

		finishedAt := time.Now()

		summary := runner.Summarize(results)
		modelNames := make([]string, 0, len(models))
		for _, m := range models {
			modelNames = append(modelNames, m.Name)
		}

		bundle := export.Bundle{
			SuiteName:  suite.Name,
			SuiteID:    suite.ID(),
			Version:    flagVersion,
			StartedAt:  startedAt,
			FinishedAt: finishedAt,
			Models:     modelNames,
			Results:    results,
			Summary:    summary,
		}

		dir, err := export.WriteAll(bundle, outDir)
		if err != nil {
			return fmt.Errorf("write outputs: %w", err)
		}
		fmt.Printf("✓ wrote results to %s\n\n", dir)
	}
	return nil
}

func resolveSuites(cfg *config.Config) ([]*bench.Suite, error) {
	if flagBench != "" {
		s, err := bench.LoadSuite(flagBench)
		if err != nil {
			return nil, err
		}
		return []*bench.Suite{s}, nil
	}
	dir, err := filepath.Abs(flagBenchDir)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(dir); err != nil {
		return nil, fmt.Errorf("benchmark dir %s not found: %w", dir, err)
	}
	suites, err := bench.LoadDir(dir)
	if err != nil {
		return nil, err
	}
	if len(suites) == 0 {
		return nil, fmt.Errorf("no *.yaml benchmark files found in %s", dir)
	}
	return suites, nil
}

func filterModels(all []config.Model, names []string) ([]config.Model, error) {
	want := map[string]bool{}
	for _, n := range names {
		want[strings.TrimSpace(n)] = true
	}
	var out []config.Model
	seen := map[string]bool{}
	for _, m := range all {
		if want[m.Name] {
			out = append(out, m)
			seen[m.Name] = true
		}
	}
	for n := range want {
		if !seen[n] {
			return nil, fmt.Errorf("model %q not found in config", n)
		}
	}
	return out, nil
}

func pickSuites(suites []*bench.Suite) ([]*bench.Suite, error) {
	items := make([]tui.Item, len(suites))
	for i, s := range suites {
		sub := fmt.Sprintf("%d test(s)", len(s.Tests))
		if s.Description != "" {
			sub = s.Description + "  ·  " + sub
		}
		items[i] = tui.Item{Label: s.Name, Sub: sub, Default: true}
	}
	indices, err := tui.SelectMulti("Select benchmarks to run", "", items)
	if err != nil {
		return nil, err
	}
	out := make([]*bench.Suite, 0, len(indices))
	for _, i := range indices {
		out = append(out, suites[i])
	}
	return out, nil
}

func pickModels(models []config.Model) ([]config.Model, error) {
	items := make([]tui.Item, len(models))
	for i, m := range models {
		sub := m.ID
		if m.Reasoning != nil {
			sub += "  · reasoning"
		}
		if m.Description != "" {
			sub = m.Description + "  ·  " + sub
		}
		items[i] = tui.Item{Label: m.Name, Sub: sub, Default: true}
	}
	indices, err := tui.SelectMulti("Select models to run against", "", items)
	if err != nil {
		return nil, err
	}
	out := make([]config.Model, 0, len(indices))
	for _, i := range indices {
		out = append(out, models[i])
	}
	return out, nil
}

// drainPlain consumes events into stdout when --no-tui is set.
func drainPlain(events <-chan runner.Event, finalCh <-chan []runner.Result) []runner.Result {
	for ev := range events {
		switch ev.Kind {
		case runner.EventPlan:
			fmt.Println("plan:")
			for m, n := range ev.TotalPerModel {
				fmt.Printf("  %s: %d runs\n", m, n)
			}
		case runner.EventDone:
			r := ev.Result
			status := ""
			if r.Correct != nil {
				if *r.Correct {
					status = " ✓"
				} else {
					status = " ✗"
				}
			}
			fmt.Printf("[done] %s test=%d run=%d (%dms, %dtok, $%.4f)%s\n",
				r.Model, r.TestIndex+1, r.RunNumber, r.DurationMs, r.CompletionTokens, r.Cost, status)
		case runner.EventError:
			r := ev.Result
			fmt.Printf("[err ] %s test=%d run=%d (%dms): %s\n",
				r.Model, r.TestIndex+1, r.RunNumber, r.DurationMs, r.Error)
		case runner.EventFinished:
			fmt.Println("finished")
		}
	}
	return <-finalCh
}
