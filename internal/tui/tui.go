package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sri/llmbench/internal/runner"
)

// Run executes the runner under a bubbletea program, displaying live progress,
// and returns the final results once everything is done.
func Run(ctx context.Context, events <-chan runner.Event, finalCh <-chan []runner.Result) ([]runner.Result, error) {
	m := newModel(events, finalCh)
	p := tea.NewProgram(m)

	finalModel, err := p.Run()
	if err != nil {
		return nil, err
	}
	mm := finalModel.(*model)
	if mm.err != nil {
		return mm.results, mm.err
	}
	return mm.results, nil
}

type modelStats struct {
	name             string
	total            int
	completed        int
	errors           int
	correct          int
	incorrect        int
	durationSumMs    int64
	maxDurationMs    int64
	costSum          float64
	completionTokens int
}

type model struct {
	events   <-chan runner.Event
	finalCh  <-chan []runner.Result
	order    []string
	stats    map[string]*modelStats
	startedAt time.Time
	finished bool
	results  []runner.Result
	err      error
	width    int
	height   int
}

func newModel(events <-chan runner.Event, finalCh <-chan []runner.Result) *model {
	return &model{
		events:    events,
		finalCh:   finalCh,
		stats:     map[string]*modelStats{},
		startedAt: time.Now(),
	}
}

type evtMsg runner.Event
type finalMsg struct{ results []runner.Result }
type tickMsg time.Time

func waitEvent(ev <-chan runner.Event) tea.Cmd {
	return func() tea.Msg {
		e, ok := <-ev
		if !ok {
			return nil
		}
		return evtMsg(e)
	}
}

func waitFinal(f <-chan []runner.Result) tea.Cmd {
	return func() tea.Msg {
		r, ok := <-f
		if !ok {
			return nil
		}
		return finalMsg{results: r}
	}
}

func tick() tea.Cmd {
	return tea.Tick(200*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(waitEvent(m.events), waitFinal(m.finalCh), tick())
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = v.Width
		m.height = v.Height
		return m, nil

	case tea.KeyMsg:
		switch v.String() {
		case "ctrl+c", "q":
			return m, tea.Quit
		}

	case tickMsg:
		if m.finished {
			return m, nil
		}
		return m, tick()

	case evtMsg:
		e := runner.Event(v)
		switch e.Kind {
		case runner.EventPlan:
			for name, total := range e.TotalPerModel {
				m.stats[name] = &modelStats{name: name, total: total}
				m.order = append(m.order, name)
			}
			sort.Strings(m.order)
		case runner.EventDone, runner.EventError:
			s := m.stats[e.Model]
			if s == nil {
				s = &modelStats{name: e.Model}
				m.stats[e.Model] = s
				m.order = append(m.order, e.Model)
			}
			r := e.Result
			s.completed++
			s.durationSumMs += r.DurationMs
			if r.DurationMs > s.maxDurationMs {
				s.maxDurationMs = r.DurationMs
			}
			s.costSum += r.Cost
			s.completionTokens += r.CompletionTokens
			if r.Error != "" {
				s.errors++
			} else if r.Correct != nil && *r.Correct {
				s.correct++
			} else if r.Correct != nil {
				s.incorrect++
			}
		case runner.EventFinished:
			m.finished = true
		}
		return m, waitEvent(m.events)

	case finalMsg:
		m.results = v.results
		return m, tea.Quit
	}
	return m, nil
}

var (
	headerStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15")).Underline(true)
	titleStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("13"))
	dimStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	greenStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	yellowStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	redStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	cyanStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("14"))
	magentaStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("13"))
	whiteStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("15"))
)

func (m *model) View() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("llmbench"))
	b.WriteString("  ")
	b.WriteString(dimStyle.Render(fmt.Sprintf("elapsed %s", time.Since(m.startedAt).Round(time.Second))))
	b.WriteString("\n\n")

	headers := []string{"Model", "Done", "% Right", "Errors", "Avg Cost", "Avg Tokens", "TPS", "Avg Dur", "Slowest"}
	rows := make([][]string, 0, len(m.order))
	pcts := make([]int, 0, len(m.order))
	hasErr := make([]bool, 0, len(m.order))
	hasPct := make([]bool, 0, len(m.order))

	var (
		totalAll, doneAll, errAll, correctAll, answeredAll int
		durSumAll                                          int64
		costAll                                            float64
		tokensAll                                          int
	)

	for _, name := range m.order {
		s := m.stats[name]
		totalAll += s.total
		doneAll += s.completed
		errAll += s.errors
		correctAll += s.correct
		answeredAll += s.correct + s.incorrect
		durSumAll += s.durationSumMs
		costAll += s.costSum
		tokensAll += s.completionTokens

		done := fmt.Sprintf("%d/%d", s.completed, s.total)
		answered := s.correct + s.incorrect
		pct := -1
		pctStr := "-"
		if answered > 0 {
			pct = int(float64(s.correct) / float64(answered) * 100)
			pctStr = fmt.Sprintf("%d%%", pct)
		}
		errStr := "-"
		if s.errors > 0 {
			errStr = fmt.Sprintf("%d", s.errors)
		}
		var avgCost, avgTokens, tps, avgDur, slow string
		if s.completed > 0 {
			avgCost = fmt.Sprintf("$%.4f", s.costSum/float64(s.completed))
			avgTokens = fmt.Sprintf("%d", s.completionTokens/s.completed)
			avgDur = fmt.Sprintf("%.2fs", float64(s.durationSumMs)/float64(s.completed)/1000)
		} else {
			avgCost, avgTokens, avgDur = "-", "-", "-"
		}
		if s.durationSumMs > 0 {
			tps = fmt.Sprintf("%.1f", float64(s.completionTokens)/(float64(s.durationSumMs)/1000))
		} else {
			tps = "-"
		}
		if s.maxDurationMs > 0 {
			slow = fmt.Sprintf("%.2fs", float64(s.maxDurationMs)/1000)
		} else {
			slow = "-"
		}

		rows = append(rows, []string{name, done, pctStr, errStr, avgCost, avgTokens, tps, avgDur, slow})
		pcts = append(pcts, pct)
		hasErr = append(hasErr, s.errors > 0)
		hasPct = append(hasPct, answered > 0)
	}

	// Compute column widths
	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = len(h)
	}
	for _, row := range rows {
		for i, c := range row {
			if len(c) > widths[i] {
				widths[i] = len(c)
			}
		}
	}

	// Header row
	for i, h := range headers {
		if i > 0 {
			b.WriteString("  ")
		}
		b.WriteString(headerStyle.Render(padRight(h, widths[i])))
	}
	b.WriteString("\n")

	for ri, row := range rows {
		for i, c := range row {
			if i > 0 {
				b.WriteString("  ")
			}
			cell := padRight(c, widths[i])
			if i == 0 {
				b.WriteString(whiteStyle.Render(cell))
				continue
			}
			cell = padLeft(c, widths[i])
			switch i {
			case 1: // Done
				b.WriteString(whiteStyle.Render(cell))
			case 2: // % Right
				if hasPct[ri] {
					b.WriteString(pctStyle(pcts[ri]).Render(cell))
				} else {
					b.WriteString(dimStyle.Render(cell))
				}
			case 3: // Errors
				if hasErr[ri] {
					b.WriteString(redStyle.Render(cell))
				} else {
					b.WriteString(dimStyle.Render(cell))
				}
			case 4: // Avg Cost
				if c == "-" {
					b.WriteString(dimStyle.Render(cell))
				} else {
					b.WriteString(greenStyle.Render(cell))
				}
			case 5: // Avg Tokens
				if c == "-" {
					b.WriteString(dimStyle.Render(cell))
				} else {
					b.WriteString(cyanStyle.Render(cell))
				}
			case 6: // TPS
				if c == "-" {
					b.WriteString(dimStyle.Render(cell))
				} else {
					b.WriteString(cyanStyle.Render(cell))
				}
			case 7: // Avg Dur
				if c == "-" {
					b.WriteString(dimStyle.Render(cell))
				} else {
					b.WriteString(yellowStyle.Render(cell))
				}
			case 8: // Slowest
				if c == "-" {
					b.WriteString(dimStyle.Render(cell))
				} else {
					b.WriteString(magentaStyle.Render(cell))
				}
			default:
				b.WriteString(cell)
			}
		}
		b.WriteString("\n")
	}

	// Progress bar + overall line
	b.WriteString("\n")
	b.WriteString(progressBar(doneAll, totalAll, m.width))
	b.WriteString("\n")

	overallPct := -1
	if answeredAll > 0 {
		overallPct = int(float64(correctAll) / float64(answeredAll) * 100)
	}
	overallPctStr := "-"
	if overallPct >= 0 {
		overallPctStr = fmt.Sprintf("%d%%", overallPct)
	}
	avgDurAll := "-"
	if doneAll > 0 {
		avgDurAll = fmt.Sprintf("%.2fs", float64(durSumAll)/float64(doneAll)/1000)
	}

	overall := fmt.Sprintf("Overall: %s/%s • %s correct • %s errors • %s avg • $%.4f total",
		greenStyle.Render(fmt.Sprintf("%d", doneAll)),
		whiteStyle.Render(fmt.Sprintf("%d", totalAll)),
		pctStyle(overallPct).Render(overallPctStr),
		redStyleIf(errAll).Render(fmt.Sprintf("%d", errAll)),
		cyanStyle.Render(avgDurAll),
		costAll,
	)
	b.WriteString(overall)
	b.WriteString("\n")

	if !m.finished {
		b.WriteString(dimStyle.Render("\npress q to quit"))
	} else {
		b.WriteString(greenStyle.Render("\nfinished"))
	}
	return b.String()
}

func padRight(s string, w int) string {
	if len(s) >= w {
		return s
	}
	return s + strings.Repeat(" ", w-len(s))
}

func padLeft(s string, w int) string {
	if len(s) >= w {
		return s
	}
	return strings.Repeat(" ", w-len(s)) + s
}

func pctStyle(p int) lipgloss.Style {
	switch {
	case p < 0:
		return dimStyle
	case p >= 80:
		return greenStyle
	case p >= 50:
		return yellowStyle
	default:
		return redStyle
	}
}

func redStyleIf(n int) lipgloss.Style {
	if n == 0 {
		return dimStyle
	}
	return redStyle
}

func progressBar(done, total, termWidth int) string {
	width := 40
	if termWidth > 60 {
		width = termWidth - 30
		if width > 80 {
			width = 80
		}
	}
	ratio := 0.0
	if total > 0 {
		ratio = float64(done) / float64(total)
	}
	if ratio > 1 {
		ratio = 1
	}
	filled := int(float64(width) * ratio)
	empty := width - filled
	bar := greenStyle.Render(strings.Repeat("█", filled)) + dimStyle.Render(strings.Repeat("░", empty))
	pct := int(ratio * 100)
	return fmt.Sprintf("[%s] %s (%d/%d)", bar, cyanStyle.Render(fmt.Sprintf("%d%%", pct)), done, total)
}
