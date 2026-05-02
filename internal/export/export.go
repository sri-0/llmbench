package export

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sri/llmbench/internal/runner"
)

type Bundle struct {
	SuiteName string           `json:"suite"`
	SuiteID   string           `json:"suite_id"`
	Version   string           `json:"version,omitempty"`
	StartedAt time.Time        `json:"started_at"`
	FinishedAt time.Time       `json:"finished_at"`
	Models    []string         `json:"models"`
	Results   []runner.Result  `json:"results"`
	Summary   []runner.Summary `json:"summary"`
}

// WriteAll writes JSON, CSV, and Markdown into outDir/<suiteID>/<version>/.
// Returns the directory used.
func WriteAll(b Bundle, outDir string) (string, error) {
	version := b.Version
	if version == "" {
		version = "unversioned"
	}
	dir := filepath.Join(outDir, b.SuiteID, version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	ts := time.Now().Format("20060102-150405")

	if err := writeJSON(filepath.Join(dir, "results-"+ts+".json"), b); err != nil {
		return dir, err
	}
	if err := writeCSV(filepath.Join(dir, "results-"+ts+".csv"), b.Results); err != nil {
		return dir, err
	}
	if err := writeSummaryCSV(filepath.Join(dir, "summary-"+ts+".csv"), b.Summary); err != nil {
		return dir, err
	}
	if err := writeMarkdown(filepath.Join(dir, "results-"+ts+".md"), b); err != nil {
		return dir, err
	}
	return dir, nil
}

func writeJSON(path string, b Bundle) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	return enc.Encode(b)
}

func writeCSV(path string, results []runner.Result) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	defer w.Flush()

	header := []string{
		"timestamp", "suite", "model", "model_id",
		"test_index", "test_name", "run_number",
		"prompt", "output", "correct", "error",
		"duration_ms", "prompt_tokens", "completion_tokens", "cost",
	}
	if err := w.Write(header); err != nil {
		return err
	}
	for _, r := range results {
		correct := ""
		if r.Correct != nil {
			if *r.Correct {
				correct = "true"
			} else {
				correct = "false"
			}
		}
		row := []string{
			r.Timestamp.Format(time.RFC3339),
			r.SuiteName,
			r.Model,
			r.ModelID,
			strconv.Itoa(r.TestIndex),
			r.TestName,
			strconv.Itoa(r.RunNumber),
			r.Prompt,
			r.Output,
			correct,
			r.Error,
			strconv.FormatInt(r.DurationMs, 10),
			strconv.Itoa(r.PromptTokens),
			strconv.Itoa(r.CompletionTokens),
			strconv.FormatFloat(r.Cost, 'f', 6, 64),
		}
		if err := w.Write(row); err != nil {
			return err
		}
	}
	return nil
}

func writeSummaryCSV(path string, sums []runner.Summary) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	defer w.Flush()

	header := []string{
		"model", "model_id", "total", "correct", "incorrect", "errors",
		"success_rate_pct", "error_rate_pct",
		"avg_duration_ms", "total_cost", "avg_cost_per_test",
		"total_completion_tokens", "tokens_per_second",
	}
	if err := w.Write(header); err != nil {
		return err
	}
	for _, s := range sums {
		row := []string{
			s.Model, s.ModelID,
			strconv.Itoa(s.Total),
			strconv.Itoa(s.Correct),
			strconv.Itoa(s.Incorrect),
			strconv.Itoa(s.Errors),
			strconv.FormatFloat(s.SuccessRate, 'f', 2, 64),
			strconv.FormatFloat(s.ErrorRate, 'f', 2, 64),
			strconv.FormatInt(s.AvgDurationMs, 10),
			strconv.FormatFloat(s.TotalCost, 'f', 6, 64),
			strconv.FormatFloat(s.AvgCostPerTest, 'f', 6, 64),
			strconv.Itoa(s.TotalTokens),
			strconv.FormatFloat(s.TokensPerSecond, 'f', 2, 64),
		}
		if err := w.Write(row); err != nil {
			return err
		}
	}
	return nil
}

func writeMarkdown(path string, b Bundle) error {
	var sb strings.Builder
	fmt.Fprintf(&sb, "# %s — Benchmark Results\n\n", b.SuiteName)
	if b.Version != "" {
		fmt.Fprintf(&sb, "**Version:** `%s`  \n", b.Version)
	}
	fmt.Fprintf(&sb, "**Started:** %s  \n", b.StartedAt.Format(time.RFC1123))
	fmt.Fprintf(&sb, "**Finished:** %s  \n", b.FinishedAt.Format(time.RFC1123))
	fmt.Fprintf(&sb, "**Duration:** %s  \n", b.FinishedAt.Sub(b.StartedAt).Round(time.Millisecond))
	fmt.Fprintf(&sb, "**Models:** %s  \n", strings.Join(b.Models, ", "))
	fmt.Fprintf(&sb, "**Total runs:** %d\n\n", len(b.Results))

	// Summary table
	sb.WriteString("## Summary\n\n")
	sb.WriteString("| Model | Total | Correct | Incorrect | Errors | Success | Avg Dur | Total Cost | Tokens/s |\n")
	sb.WriteString("|---|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	for _, s := range b.Summary {
		fmt.Fprintf(&sb, "| %s | %d | %d | %d | %d | %.1f%% | %dms | $%.4f | %.1f |\n",
			s.Model, s.Total, s.Correct, s.Incorrect, s.Errors,
			s.SuccessRate, s.AvgDurationMs, s.TotalCost, s.TokensPerSecond,
		)
	}
	sb.WriteString("\n")

	// Group results by test_index
	byTest := map[int][]runner.Result{}
	for _, r := range b.Results {
		byTest[r.TestIndex] = append(byTest[r.TestIndex], r)
	}
	keys := make([]int, 0, len(byTest))
	for k := range byTest {
		keys = append(keys, k)
	}
	sort.Ints(keys)

	sb.WriteString("## Test Details\n\n")
	for _, k := range keys {
		results := byTest[k]
		first := results[0]
		title := first.TestName
		if title == "" {
			title = fmt.Sprintf("Test %d", k+1)
		}
		fmt.Fprintf(&sb, "### %s\n\n", title)
		fmt.Fprintf(&sb, "**Prompt:** %s\n\n", quoteBlock(first.Prompt))
		if len(first.Answers) > 0 {
			fmt.Fprintf(&sb, "**Expected answers:** %s  \n", joinCode(first.Answers))
		}
		if len(first.NegativeAnswers) > 0 {
			fmt.Fprintf(&sb, "**Negative answers (auto-fail):** %s  \n", joinCode(first.NegativeAnswers))
		}
		sb.WriteString("\n")

		// Sort by model name then run number
		sort.SliceStable(results, func(i, j int) bool {
			if results[i].Model != results[j].Model {
				return results[i].Model < results[j].Model
			}
			return results[i].RunNumber < results[j].RunNumber
		})
		for _, r := range results {
			status := "·"
			if r.Error != "" {
				status = "❌ error"
			} else if r.Correct != nil {
				if *r.Correct {
					status = "✅"
				} else {
					status = "❌"
				}
			}
			ans := r.Output
			if r.Error != "" {
				ans = r.Error
			}
			ans = strings.ReplaceAll(strings.TrimSpace(ans), "\n", " ")
			if len(ans) > 400 {
				ans = ans[:400] + "…"
			}
			fmt.Fprintf(&sb, "- **%s** run %d (%dms, $%.4f, %d tok): %s %s\n",
				r.Model, r.RunNumber, r.DurationMs, r.Cost, r.CompletionTokens, status, ans)
		}
		sb.WriteString("\n")
	}

	return os.WriteFile(path, []byte(sb.String()), 0o644)
}

func quoteBlock(s string) string {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "\n") {
		return "“" + s + "”"
	}
	var b strings.Builder
	b.WriteString("\n\n```\n")
	b.WriteString(s)
	b.WriteString("\n```\n")
	return b.String()
}

func joinCode(xs []string) string {
	out := make([]string, 0, len(xs))
	for _, x := range xs {
		out = append(out, "`"+x+"`")
	}
	return strings.Join(out, ", ")
}
