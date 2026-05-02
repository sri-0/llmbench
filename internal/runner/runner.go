package runner

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/sri/llmbench/internal/bench"
	"github.com/sri/llmbench/internal/config"
)

// Result is the outcome of a single test run (one model x one test x one run).
type Result struct {
	SuiteName     string        `json:"suite"`
	SuiteID       string        `json:"suite_id"`
	TestIndex     int           `json:"test_index"`
	TestName      string        `json:"test_name,omitempty"`
	RunNumber     int           `json:"run_number"`
	Model         string        `json:"model"`
	ModelID       string        `json:"model_id"`
	Prompt        string        `json:"prompt"`
	SystemPrompt  string        `json:"system_prompt,omitempty"`
	Answers       []string      `json:"answers,omitempty"`
	NegativeAnswers []string    `json:"negative_answers,omitempty"`
	Output        string        `json:"output,omitempty"`
	Correct       *bool         `json:"correct,omitempty"`
	Error         string        `json:"error,omitempty"`
	DurationMs    int64         `json:"duration_ms"`
	PromptTokens  int           `json:"prompt_tokens"`
	CompletionTokens int        `json:"completion_tokens"`
	Cost          float64       `json:"cost"`
	Timestamp     time.Time     `json:"timestamp"`
}

// Event is a streaming update emitted while the runner runs.
type Event struct {
	Kind  EventKind
	Model string
	// Plan-only fields:
	TotalPerModel map[string]int
	// Result-bearing fields (Done/Error):
	Result *Result
	// Aggregate finish:
	Finished bool
}

type EventKind int

const (
	EventPlan EventKind = iota
	EventStart
	EventDone
	EventError
	EventFinished
)

// RunOptions controls one run() invocation.
type RunOptions struct {
	Suite       *bench.Suite
	Models      []config.Model
	Cfg         *config.Config
	RunsPerTest int
	Concurrency int
	Timeout     time.Duration
}

// Run executes the suite across all models concurrently. It pushes events
// to the returned channel and closes it when finished. Results are also
// returned in order of completion.
func Run(ctx context.Context, opts RunOptions) (<-chan Event, <-chan []Result) {
	events := make(chan Event, 256)
	finalCh := make(chan []Result, 1)

	go func() {
		defer close(events)

		// Build work queue: every (test, model, run) triple.
		type job struct {
			testIdx     int
			test        bench.TestCase
			model       config.Model
			runNumber   int
		}
		jobs := make([]job, 0, len(opts.Suite.Tests)*len(opts.Models)*opts.RunsPerTest)
		totalPerModel := map[string]int{}
		for ti, t := range opts.Suite.Tests {
			for _, m := range opts.Models {
				for r := 1; r <= opts.RunsPerTest; r++ {
					jobs = append(jobs, job{testIdx: ti, test: t, model: m, runNumber: r})
				}
				totalPerModel[m.Name] += opts.RunsPerTest
			}
		}

		events <- Event{Kind: EventPlan, TotalPerModel: totalPerModel}

		// Build per-model client cache (one HTTP client per model with its endpoint/key).
		clients := map[string]*Client{}
		var clientMu sync.Mutex
		clientFor := func(m config.Model) *Client {
			clientMu.Lock()
			defer clientMu.Unlock()
			if c, ok := clients[m.Name]; ok {
				return c
			}
			c := NewClient(opts.Cfg.ResolveEndpoint(m), opts.Cfg.ResolveAPIKey(m), opts.Timeout+5*time.Second)
			clients[m.Name] = c
			return c
		}

		var (
			results   = make([]Result, 0, len(jobs))
			resultsMu sync.Mutex
			wg        sync.WaitGroup
		)

		// Semaphore for global concurrency cap.
		sem := make(chan struct{}, max1(opts.Concurrency))
		jobCh := make(chan job)

		// Producer
		go func() {
			defer close(jobCh)
			for _, j := range jobs {
				select {
				case <-ctx.Done():
					return
				case jobCh <- j:
				}
			}
		}()

		// Workers — one goroutine per concurrency slot
		for w := 0; w < max1(opts.Concurrency); w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := range jobCh {
					sem <- struct{}{}
					func() {
						defer func() { <-sem }()
						res := executeJob(ctx, j.testIdx, j.test, j.model, j.runNumber, opts, clientFor(j.model))

						resultsMu.Lock()
						results = append(results, res)
						resultsMu.Unlock()

						if res.Error != "" {
							events <- Event{Kind: EventError, Model: res.Model, Result: &res}
						} else {
							events <- Event{Kind: EventDone, Model: res.Model, Result: &res}
						}
					}()
				}
			}()
		}

		// Emit Start events as a separate stream — actually we'll emit them inline
		// in executeJob via a callback to keep things simple. (Not used for now.)
		_ = func() {}

		wg.Wait()
		events <- Event{Kind: EventFinished, Finished: true}
		finalCh <- results
		close(finalCh)
	}()

	return events, finalCh
}

func executeJob(parent context.Context, testIdx int, t bench.TestCase, m config.Model, runNumber int, opts RunOptions, client *Client) Result {
	res := Result{
		SuiteName:       opts.Suite.Name,
		SuiteID:         opts.Suite.ID(),
		TestIndex:       testIdx,
		TestName:        t.Name,
		RunNumber:       runNumber,
		Model:           m.Name,
		ModelID:         m.ID,
		Prompt:          t.Prompt,
		SystemPrompt:    opts.Suite.SystemPrompt,
		Answers:         t.Answers,
		NegativeAnswers: t.NegativeAnswers,
		Timestamp:       time.Now(),
	}

	temp := opts.Cfg.Defaults.Temperature
	if m.Temperature != nil {
		temp = *m.Temperature
	}
	tempPtr := &temp

	ctx, cancel := context.WithTimeout(parent, opts.Timeout)
	defer cancel()

	start := time.Now()
	out, err := client.Chat(ctx, ChatRequest{
		ModelID:     m.ID,
		System:      opts.Suite.SystemPrompt,
		Prompt:      t.Prompt,
		Temperature: tempPtr,
		MaxTokens:   m.MaxTokens,
		Reasoning:   m.Reasoning,
		Extra:       m.Extra,
	})
	res.DurationMs = time.Since(start).Milliseconds()

	if err != nil {
		res.Error = err.Error()
		return res
	}

	res.Output = out.Text
	res.PromptTokens = out.PromptTokens
	res.CompletionTokens = out.CompletionTokens
	res.Cost = out.Cost

	if len(t.Answers) > 0 {
		c := t.IsCorrect(out.Text)
		res.Correct = &c
	}
	return res
}

func max1(n int) int {
	if n < 1 {
		return 1
	}
	return n
}

// Summary aggregates per-model statistics.
type Summary struct {
	Model            string  `json:"model"`
	ModelID          string  `json:"model_id"`
	Total            int     `json:"total"`
	Correct          int     `json:"correct"`
	Incorrect        int     `json:"incorrect"`
	Errors           int     `json:"errors"`
	SuccessRate      float64 `json:"success_rate"`
	ErrorRate        float64 `json:"error_rate"`
	AvgDurationMs    int64   `json:"avg_duration_ms"`
	TotalCost        float64 `json:"total_cost"`
	AvgCostPerTest   float64 `json:"avg_cost_per_test"`
	TotalTokens      int     `json:"total_completion_tokens"`
	TokensPerSecond  float64 `json:"tokens_per_second"`
}

// Summarize produces per-model summaries from raw results.
func Summarize(results []Result) []Summary {
	type acc struct {
		modelID    string
		total      int
		correct    int
		incorrect  int
		errors     int
		durationMs int64
		cost       float64
		tokens     int
	}
	m := map[string]*acc{}
	for _, r := range results {
		a, ok := m[r.Model]
		if !ok {
			a = &acc{modelID: r.ModelID}
			m[r.Model] = a
		}
		a.total++
		a.durationMs += r.DurationMs
		a.cost += r.Cost
		a.tokens += r.CompletionTokens
		switch {
		case r.Error != "":
			a.errors++
		case r.Correct != nil && *r.Correct:
			a.correct++
		case r.Correct != nil:
			a.incorrect++
		}
	}
	out := make([]Summary, 0, len(m))
	for name, a := range m {
		s := Summary{
			Model:       name,
			ModelID:     a.modelID,
			Total:       a.total,
			Correct:     a.correct,
			Incorrect:   a.incorrect,
			Errors:      a.errors,
			TotalCost:   a.cost,
			TotalTokens: a.tokens,
		}
		if a.total > 0 {
			s.SuccessRate = float64(a.correct) / float64(a.total) * 100
			s.ErrorRate = float64(a.errors) / float64(a.total) * 100
			s.AvgDurationMs = a.durationMs / int64(a.total)
			s.AvgCostPerTest = a.cost / float64(a.total)
		}
		if a.durationMs > 0 {
			s.TokensPerSecond = float64(a.tokens) / (float64(a.durationMs) / 1000)
		}
		out = append(out, s)
	}
	// Stable sort by success rate desc, then duration asc
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j].SuccessRate > out[i].SuccessRate ||
				(out[j].SuccessRate == out[i].SuccessRate && out[j].AvgDurationMs < out[i].AvgDurationMs) {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

// Brief exposes Result fields used by the TUI without exporting too much.
func (r Result) Brief() string {
	if r.Error != "" {
		return fmt.Sprintf("err: %s", r.Error)
	}
	return r.Output
}
