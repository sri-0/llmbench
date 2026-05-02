package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Generate a sample config.yaml + benchmarks/ directory",
	RunE:  doInit,
}

var flagInitForce bool

func init() {
	initCmd.Flags().BoolVarP(&flagInitForce, "force", "f", false, "overwrite existing files")
	rootCmd.AddCommand(initCmd)
}

const sampleConfig = `# llmbench config — points at an OpenAI-compatible endpoint
endpoint: https://openrouter.ai/api/v1
api_key_env: OPENROUTER_API_KEY   # set $OPENROUTER_API_KEY in your shell

defaults:
  concurrency: 8
  runs_per_test: 3
  timeout_seconds: 120
  temperature: 1.0
  output_dir: ./results

models:
  - name: claude-sonnet-4.6
    id: anthropic/claude-sonnet-4.6
  - name: gpt-5.1
    id: openai/gpt-5.1
  - name: gemini-3-pro
    id: google/gemini-3-pro-preview
  - name: grok-4.1-fast
    id: x-ai/grok-4.1-fast
  - name: kimi-k2-thinking
    id: moonshotai/kimi-k2-thinking
`

const sampleBench = `name: General Knowledge
description: Quick sanity check across models
system_prompt: |
  You are a precise assistant. Answer concisely with just the requested fact.

tests:
  - name: capital-france
    prompt: What is the capital of France?
    answers: ["Paris"]

  - name: water-formula
    prompt: What is the chemical formula of water?
    answers: ["H2O", "H₂O"]
    negative_answers: ["H3O"]

  - name: speed-of-light
    prompt: What is the approximate speed of light in vacuum, in km/s?
    answers: ["299,792", "299792", "300,000", "300000"]
`

const sampleEnv = `# llmbench environment — loaded automatically from ./.env
# Set the API key your config references (default: OPENROUTER_API_KEY).
OPENROUTER_API_KEY=sk-or-v1-replace-me

# Optional: override the endpoint without editing config.yaml
# OPENROUTER_BASE_URL=https://openrouter.ai/api/v1
`

func doInit(cmd *cobra.Command, args []string) error {
	if err := writeIfNew("config.yaml", sampleConfig); err != nil {
		return err
	}
	if err := writeIfNew(".env", sampleEnv); err != nil {
		return err
	}
	if err := os.MkdirAll("benchmarks", 0o755); err != nil {
		return err
	}
	if err := writeIfNew(filepath.Join("benchmarks", "general-knowledge.yaml"), sampleBench); err != nil {
		return err
	}
	fmt.Println("✓ wrote config.yaml")
	fmt.Println("✓ wrote .env (edit and set OPENROUTER_API_KEY)")
	fmt.Println("✓ wrote benchmarks/general-knowledge.yaml")
	fmt.Println()
	fmt.Println("Next:")
	fmt.Println("  $EDITOR .env       # paste your OpenRouter key")
	fmt.Println("  llmbench run")
	return nil
}

func writeIfNew(path, content string) error {
	if _, err := os.Stat(path); err == nil && !flagInitForce {
		fmt.Printf("- skipping %s (exists, use --force to overwrite)\n", path)
		return nil
	}
	return os.WriteFile(path, []byte(content), 0o644)
}
