package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/joho/godotenv"
	"github.com/spf13/cobra"
)

var (
	flagEnvFile  string
	flagNoEnv    bool
	flagEnvDebug bool
)

var rootCmd = &cobra.Command{
	Use:   "llmbench",
	Short: "Benchmark LLMs against YAML-defined prompt suites",
	Long: `llmbench runs concurrent prompt benchmarks across one or more LLMs
that share an OpenAI-compatible API (e.g. OpenRouter), and exports results
as Markdown, JSON, and CSV.

Environment variables (e.g. OPENROUTER_API_KEY) are loaded from a .env file
in the current directory by default. Override with --env-file or disable
with --no-env.`,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		return loadEnv()
	},
}

func init() {
	rootCmd.PersistentFlags().StringVar(&flagEnvFile, "env-file", "", "path to .env file (default: walk up from cwd to find .env)")
	rootCmd.PersistentFlags().BoolVar(&flagNoEnv, "no-env", false, "skip loading any .env file")
	rootCmd.PersistentFlags().BoolVar(&flagEnvDebug, "env-debug", false, "log which .env file (if any) was loaded")
}

func Execute() error {
	return rootCmd.Execute()
}

// loadEnv loads variables from a .env file into os.Environ without overriding
// existing values. Resolution order:
//  1. --env-file <path>           (error if missing)
//  2. ./.env                       (silent if missing)
//  3. walk up parent dirs for .env (silent if none found)
func loadEnv() error {
	if flagNoEnv {
		return nil
	}
	if flagEnvFile != "" {
		if err := godotenv.Load(flagEnvFile); err != nil {
			return fmt.Errorf("load env file %s: %w", flagEnvFile, err)
		}
		if flagEnvDebug {
			fmt.Fprintf(os.Stderr, "loaded env from %s\n", flagEnvFile)
		}
		return nil
	}
	if path := findEnvFile(); path != "" {
		if err := godotenv.Load(path); err != nil {
			return fmt.Errorf("load env file %s: %w", path, err)
		}
		if flagEnvDebug {
			fmt.Fprintf(os.Stderr, "loaded env from %s\n", path)
		}
	} else if flagEnvDebug {
		fmt.Fprintln(os.Stderr, "no .env file found")
	}
	return nil
}

func findEnvFile() string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	dir := cwd
	for {
		candidate := filepath.Join(dir, ".env")
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
			return candidate
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}
