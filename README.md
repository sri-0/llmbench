# llmbench

A small Go CLI for benchmarking LLMs against YAML-defined prompt suites.
Runs concurrent requests across one or more models that share an
OpenAI-compatible endpoint (OpenRouter by default), with an interactive
[bubbletea](https://github.com/charmbracelet/bubbletea) TUI for picking
benchmarks and models, a live progress view, and exports as Markdown,
JSON, and CSV.

Inspired by [skatebench](https://github.com/t3dotgg/skatebench), with the
visualizer dropped and JSON suites swapped for YAML.

---

## Features

- **YAML benchmark suites** — `system_prompt` + a list of `tests` with
  `prompt`, `answers`, and optional `negative_answers` for substring-based
  correctness scoring.
- **YAML model config** — every model is defined in `config.yaml`, with
  per-model `temperature`, `max_tokens`, `reasoning` (e.g. `effort: high`),
  and arbitrary `extra` request-body passthroughs.
- **Concurrent runner** — semaphore-bounded worker pool with one HTTP
  client per model.
- **Interactive TUI** — multi-select benchmarks, multi-select models,
  watch progress live (per-model done count, % correct, errors, avg cost,
  tokens/sec, slowest run, total cost).
- **`.env` support** — auto-loads `OPENROUTER_API_KEY` and friends from
  `.env` in the cwd (or via `--env-file`).
- **Three output formats** per run: `results-<ts>.json`, `results-<ts>.csv`,
  `results-<ts>.md`, plus a `summary-<ts>.csv` ranking.
- **Built-in security/cyber benches** — CVE recall, OWASP class
  identification, crypto pitfalls, secure code review across multiple
  languages, network/AD attacks, MITRE ATT&CK tactics, and log triage.

---

## Install

Requires Go 1.22+.

```bash
git clone <this repo> && cd llmbench
go build -o llmbench .
```

Drop `llmbench` somewhere on your `PATH` (or run `./llmbench`).

---

## Setup

1. **Set your API key.** llmbench loads `.env` automatically:

   ```bash
   echo 'OPENROUTER_API_KEY=sk-or-v1-...' > .env
   ```

   Or export it in your shell, or use `--env-file path/to/.env`.

2. **Edit `config.yaml`.** This is where models live:

   ```yaml
   endpoint: https://openrouter.ai/api/v1
   api_key_env: OPENROUTER_API_KEY

   defaults:
     concurrency: 8
     runs_per_test: 3
     timeout_seconds: 120
     temperature: 1.0
     output_dir: ./results

   models:
     - name: claude-sonnet-4.6
       id: anthropic/claude-sonnet-4.6
       description: Anthropic's general-purpose mid-tier

     - name: gpt-5.1-high
       id: openai/gpt-5.1
       description: gpt-5.1 with high reasoning effort
       reasoning:
         effort: high

     - name: deepseek-v3.2
       id: deepseek/deepseek-v3.2
       extra:
         top_p: 0.95
   ```

   - `reasoning` and `extra` are merged into the request body verbatim.
   - You can run the same `id` twice with different reasoning settings —
     just give each entry a unique `name`.
   - `endpoint` and `api_key_env` can also be overridden per-model.

3. **Drop benchmark YAMLs into `benchmarks/`.** A few are included:

   ```
   benchmarks/
     general-knowledge.yaml
     skate-tricks.yaml
     cve-knowledge.yaml
     owasp-top10.yaml
     crypto-pitfalls.yaml
     secure-code-review.yaml
     network-forensics.yaml
     mitre-attack.yaml
     log-triage.yaml
   ```

---

## Run

### Interactive (default)

```bash
./llmbench run
```

You'll see two selection screens before the live progress view:

```
Select benchmarks to run

› ●  General Knowledge                Quick sanity check  ·  3 test(s)
  ●  CVE & Vulnerability Knowledge    Recall named CVEs   ·  10 test(s)
  ●  OWASP & Vulnerability Class …    …                   ·  13 test(s)
  ○  Crypto Pitfalls                  …                   ·  10 test(s)
  ...

3 / 9 selected
↑/↓ move • space toggle • a all • n none • i invert • enter run • q quit
```

Then a similar screen for models. Then live progress.

### Non-interactive

Skip selection screens; run everything:

```bash
./llmbench run --non-interactive
```

Pre-narrow scope (skips matching selection screens automatically):

```bash
./llmbench run -b benchmarks/owasp-top10.yaml -m claude-sonnet-4.6 -m gpt-5.1
```

Plain log output instead of TUI:

```bash
./llmbench run --no-tui
```

### Common flags

| Flag | Default | What it does |
|---|---|---|
| `-c, --config <path>` | `config.yaml` | Path to model config |
| `-b, --bench <file>` | — | Run one specific suite (skips suite picker) |
| `--bench-dir <dir>` | `benchmarks` | Directory of suites |
| `-m, --model <name>` | — | Repeatable. Filter to specific model names (skips model picker) |
| `-r, --runs <N>` | config | Runs per (test, model) |
| `--concurrency <N>` | config | Max in-flight requests |
| `--timeout <s>` | config | Per-request timeout |
| `-v, --version <label>` | — | Version label, used in output paths |
| `-o, --output <dir>` | config | Output root directory |
| `--no-tui` | | Plain log lines, no TUI at all |
| `--non-interactive` | | Skip selection, run everything matching |
| `--env-file <path>` | | Load specific `.env` |
| `--no-env` | | Skip `.env` loading |
| `--env-debug` | | Log which `.env` was loaded |

---

## Benchmark YAML

```yaml
name: General Knowledge
description: Quick sanity check across models
system_prompt: |
  You are a precise assistant. Answer concisely with just the requested fact.

tests:
  - name: capital-france           # optional; used in titles + CSV
    prompt: What is the capital of France?
    answers: ["Paris"]              # any substring (case-insensitive) → correct

  - name: water-formula
    prompt: What is the chemical formula of water?
    answers: ["H2O", "H₂O"]
    negative_answers: ["H3O"]       # any match → automatic fail
```

Correctness is determined by case-insensitive substring matching against
`answers`, with `negative_answers` taking precedence (any match auto-fails).
Tests with no `answers` still run — you'll get latency, tokens, and cost,
just no correctness score.

---

## Output

Every run writes into `<output_dir>/<suite-id>/<version-or-unversioned>/`:

```
results/
  owasp-top10/
    unversioned/
      results-20260502-153012.json   # full per-run results + summary
      results-20260502-153012.csv    # flat CSV, one row per run
      results-20260502-153012.md     # human-readable report w/ ✅/❌ per run
      summary-20260502-153012.csv    # per-model rankings
```

The summary is sorted by success rate descending, ties broken by avg
duration ascending.

---

## Layout

```
llmbench/
├── main.go
├── cmd/
│   ├── root.go              # cobra root, .env loader, persistent flags
│   └── run.go                # the run subcommand
├── internal/
│   ├── config/               # config.yaml loader (endpoint, models, defaults)
│   ├── bench/                # *.yaml suite loader + IsCorrect matcher
│   ├── runner/
│   │   ├── client.go         # openai-go wrapper w/ reasoning/extra passthrough
│   │   └── runner.go         # concurrent worker pool + event stream
│   ├── tui/
│   │   ├── select.go         # multi-select bubbletea screen
│   │   └── tui.go            # live progress bubbletea screen
│   └── export/
│       └── export.go         # md / json / csv writers
├── benchmarks/               # all *.yaml suites
├── config.yaml               # model definitions
└── .env                      # OPENROUTER_API_KEY=...   (gitignored)
```

---

## License

MIT.
