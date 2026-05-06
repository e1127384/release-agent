package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"release-agent/internal/ado"
	"release-agent/internal/approval"
	"release-agent/internal/llm"
	"release-agent/internal/state"
	"release-agent/internal/workflow"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(1)
	}

	ctx := context.Background()
	cmd := os.Args[1]

	switch cmd {
	case "init":
		must(initSample())
	case "workflow":
		must(handleWorkflow(ctx, os.Args[2:]))
	default:
		usage()
		os.Exit(1)
	}
}

func handleWorkflow(ctx context.Context, args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("missing workflow subcommand")
	}

	sub := args[0]
	fs := flag.NewFlagSet("workflow "+sub, flag.ExitOnError)
	file := fs.String("file", "workflows/sample-release.json", "workflow definition file")
	release := fs.String("release", "", "release id")
	statePath := fs.String("state", ".release-agent-state.json", "state file path")
	interval := fs.Duration("refresh", 5*time.Second, "dashboard refresh interval")
	watch := fs.Bool("watch", false, "keep dashboard open and auto-refresh")
	out := fs.String("out", "", "output file path for exports")
	dryRun := fs.Bool("dry-run", false, "show intended actions without writing to ADO")
	_ = fs.Parse(args[1:])

	store, err := state.NewJSONStore(*statePath)
	if err != nil {
		return err
	}

	wf, err := workflow.LoadDefinition(*file)
	if err != nil {
		return err
	}
	if *release != "" {
		wf.Release.ID = *release
	}

	deps := workflow.Dependencies{
		ADO:      ado.NewClientFromEnv(),
		LLM:      llm.NewClientFromEnv(),
		Approval: approval.NewCLIApproval(),
		Store:    store,
		DryRun:   *dryRun,
	}

	runner := workflow.NewRunner(deps)

	switch sub {
	case "run", "resume":
		return runner.Run(ctx, wf)
	case "status":
		return runner.PrintStatus(ctx, wf.Release.ID, false)
	case "detail":
		return runner.PrintStatus(ctx, wf.Release.ID, true)
	case "dashboard":
		return runner.PrintRichDashboard(ctx, wf.Release.ID, *interval, *watch)
	case "export-status":
		return runner.ExportHTMLStatus(ctx, wf.Release.ID, *out)
	case "graph":
		return runner.PrintMermaid(ctx, wf)
	case "plan":
		return runner.PrintPlan(wf)
	default:
		return fmt.Errorf("unknown workflow subcommand: %s", sub)
	}
}

func usage() {
	fmt.Println(`release-agent

Commands:
  init
  workflow plan      --file workflows/sample-release.json
  workflow run       --file workflows/sample-release.json
  workflow resume    --file workflows/sample-release.json
  workflow status    --release R2026.05.01
  workflow detail    --release R2026.05.01
  workflow dashboard --release R2026.05.01
  workflow dashboard --release R2026.05.01 --watch --refresh 5s
  workflow export-status --release R2026.05.01 --out release-status.html
  workflow graph     --file workflows/sample-release.json

Environment:
  AZDO_ORG_URL   e.g. https://dev.azure.com/my-org
  AZDO_PROJECT   Azure DevOps project name
  AZDO_PAT       Azure DevOps PAT
  LLM_BASE_URL   OpenAI-compatible URL, e.g. http://localhost:11434/v1
  LLM_MODEL      e.g. qwen3
  LLM_API_KEY    optional for local models
`)
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func initSample() error {
	if err := os.MkdirAll("workflows", 0755); err != nil {
		return err
	}
	if _, err := os.Stat("workflows/sample-release.json"); err == nil {
		fmt.Println("workflows/sample-release.json already exists")
		return nil
	}
	return os.WriteFile("workflows/sample-release.json", []byte(workflow.SampleJSON), 0644)
}
