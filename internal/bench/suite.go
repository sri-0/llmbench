package bench

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

type Suite struct {
	Name         string     `yaml:"name"`
	Description  string     `yaml:"description,omitempty"`
	SystemPrompt string     `yaml:"system_prompt,omitempty"`
	Tests        []TestCase `yaml:"tests"`

	// Path is filled in after loading; not part of YAML.
	Path string `yaml:"-"`
}

type TestCase struct {
	Name            string   `yaml:"name,omitempty"`
	Prompt          string   `yaml:"prompt"`
	Answers         []string `yaml:"answers,omitempty"`
	NegativeAnswers []string `yaml:"negative_answers,omitempty"`
}

func LoadSuite(path string) (*Suite, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("read suite %s: %w", abs, err)
	}
	var s Suite
	if err := yaml.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("parse suite %s: %w", abs, err)
	}
	s.Path = abs
	if err := s.validate(); err != nil {
		return nil, err
	}
	return &s, nil
}

// LoadDir loads every *.yaml / *.yml file in dir as a Suite.
func LoadDir(dir string) ([]*Suite, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read dir %s: %w", dir, err)
	}
	var out []*Suite
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".yaml" && ext != ".yml" {
			continue
		}
		s, err := LoadSuite(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (s *Suite) validate() error {
	if s.Name == "" {
		return errors.New("suite: name is required")
	}
	if len(s.Tests) == 0 {
		return fmt.Errorf("suite %q: at least one test required", s.Name)
	}
	for i, t := range s.Tests {
		if t.Prompt == "" {
			return fmt.Errorf("suite %q: tests[%d] missing prompt", s.Name, i)
		}
	}
	return nil
}

// ID is a slug derived from the file path or name, used in output paths.
func (s *Suite) ID() string {
	if s.Path != "" {
		base := filepath.Base(s.Path)
		base = strings.TrimSuffix(base, filepath.Ext(base))
		return base
	}
	return slugify(s.Name)
}

func slugify(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevDash = false
		default:
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

// IsCorrect evaluates whether `result` satisfies the test case using
// case-insensitive substring matching against answers and negative_answers.
// If a test has no `answers`, correctness is undefined and this returns false.
func (t TestCase) IsCorrect(result string) bool {
	if len(t.Answers) == 0 {
		return false
	}
	low := strings.ToLower(result)
	for _, neg := range t.NegativeAnswers {
		if strings.Contains(low, strings.ToLower(neg)) {
			return false
		}
	}
	for _, ans := range t.Answers {
		if strings.Contains(low, strings.ToLower(ans)) {
			return true
		}
	}
	return false
}

// HasAnswers reports whether the suite has any answer assertions, in which
// case correctness can be measured.
func (s *Suite) HasAnswers() bool {
	for _, t := range s.Tests {
		if len(t.Answers) > 0 {
			return true
		}
	}
	return false
}
