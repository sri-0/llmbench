package tui

import (
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Item is one selectable row in a multi-select list.
type Item struct {
	Label   string
	Sub     string // dim secondary text shown on the same line
	Default bool   // pre-checked
}

var ErrCancelled = errors.New("selection cancelled")

// SelectMulti renders a bubbletea multi-select list and returns the indices
// of the chosen items. Returns ErrCancelled if the user pressed q/esc/ctrl+c.
func SelectMulti(title, hint string, items []Item) ([]int, error) {
	if len(items) == 0 {
		return nil, fmt.Errorf("no items to choose from")
	}
	m := newSelectModel(title, hint, items)
	prog := tea.NewProgram(m)
	finalModel, err := prog.Run()
	if err != nil {
		return nil, err
	}
	fm := finalModel.(*selectModel)
	if fm.cancelled {
		return nil, ErrCancelled
	}
	out := make([]int, 0, len(items))
	for i := range items {
		if fm.selected[i] {
			out = append(out, i)
		}
	}
	return out, nil
}

type selectModel struct {
	title     string
	hint      string
	items     []Item
	cursor    int
	selected  map[int]bool
	cancelled bool
	height    int
	width     int
	err       string
}

func newSelectModel(title, hint string, items []Item) *selectModel {
	sel := map[int]bool{}
	for i, it := range items {
		if it.Default {
			sel[i] = true
		}
	}
	return &selectModel{title: title, hint: hint, items: items, selected: sel}
}

func (m *selectModel) Init() tea.Cmd { return nil }

func (m *selectModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = v.Width
		m.height = v.Height
	case tea.KeyMsg:
		m.err = ""
		switch v.String() {
		case "ctrl+c", "q", "esc":
			m.cancelled = true
			return m, tea.Quit
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < len(m.items)-1 {
				m.cursor++
			}
		case "home", "g":
			m.cursor = 0
		case "end", "G":
			m.cursor = len(m.items) - 1
		case " ":
			m.selected[m.cursor] = !m.selected[m.cursor]
		case "a":
			for i := range m.items {
				m.selected[i] = true
			}
		case "n", "x":
			m.selected = map[int]bool{}
		case "i":
			for i := range m.items {
				m.selected[i] = !m.selected[i]
			}
		case "enter":
			if !m.anySelected() {
				m.err = "select at least one (space to toggle, a to select all)"
				return m, nil
			}
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m *selectModel) anySelected() bool {
	for _, v := range m.selected {
		if v {
			return true
		}
	}
	return false
}

var (
	checkOn  = lipgloss.NewStyle().Foreground(lipgloss.Color("10")).Render("●")
	checkOff = lipgloss.NewStyle().Foreground(lipgloss.Color("8")).Render("○")
	cursorOn = lipgloss.NewStyle().Foreground(lipgloss.Color("13")).Bold(true).Render("›")
	rowFocus = lipgloss.NewStyle().Foreground(lipgloss.Color("15")).Bold(true)
	rowDim   = lipgloss.NewStyle().Foreground(lipgloss.Color("250"))
	subText  = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
)

func (m *selectModel) View() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render(m.title))
	b.WriteString("\n")
	if m.hint != "" {
		b.WriteString(subText.Render(m.hint))
		b.WriteString("\n")
	}
	b.WriteString("\n")

	maxLabel := 0
	for _, it := range m.items {
		if len(it.Label) > maxLabel {
			maxLabel = len(it.Label)
		}
	}

	for i, it := range m.items {
		mark := checkOff
		if m.selected[i] {
			mark = checkOn
		}
		cur := " "
		if i == m.cursor {
			cur = cursorOn
		}
		labelPadded := it.Label + strings.Repeat(" ", maxLabel-len(it.Label))
		var line string
		if it.Sub != "" {
			line = fmt.Sprintf("%s %s  %s   %s", cur, mark, labelPadded, subText.Render(it.Sub))
		} else {
			line = fmt.Sprintf("%s %s  %s", cur, mark, labelPadded)
		}
		if i == m.cursor {
			b.WriteString(rowFocus.Render(line))
		} else {
			b.WriteString(rowDim.Render(line))
		}
		b.WriteString("\n")
	}

	count := 0
	for _, v := range m.selected {
		if v {
			count++
		}
	}
	b.WriteString("\n")
	b.WriteString(subText.Render(fmt.Sprintf("%d / %d selected", count, len(m.items))))
	b.WriteString("\n")
	b.WriteString(subText.Render("↑/↓ move • space toggle • a all • n none • i invert • enter run • q quit"))
	if m.err != "" {
		b.WriteString("\n")
		b.WriteString(redStyle.Render(m.err))
	}
	return b.String()
}
