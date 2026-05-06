# release-agent

A Go-based CLI workflow runner for multi-repository release orchestration using Azure DevOps work items, Azure DevOps pipelines, local approval gates, repeated monitoring, and an OpenAI-compatible LLM for release notes and summaries.

## What it does

- Runs a declarative release workflow from `workflows/sample-release.json`
- Supports multiple repositories
- Supports parallel or sequential repo build lanes
- Requests CLI approval before protected actions
- Triggers Azure DevOps pipelines
- Monitors pipeline runs repeatedly
- Generates release notes using an LLM
- Updates Azure DevOps release work items
- Persists state locally in `.release-agent-state.json`
- Supports resume/status/dashboard/graph commands

## Build

```bash
go build -o release-agent ./cmd/release-agent
```

## Configure

```bash
export AZDO_ORG_URL="https://dev.azure.com/YOUR_ORG"
export AZDO_PROJECT="YOUR_PROJECT"
export AZDO_PAT="YOUR_PAT"

export LLM_BASE_URL="http://localhost:11434/v1"
export LLM_MODEL="qwen3"
export LLM_API_KEY="local-or-empty"
```

## Run dry-run first

```bash
./release-agent workflow plan --file workflows/sample-release.json
./release-agent workflow run --file workflows/sample-release.json --dry-run
```

## Run against Azure DevOps

```bash
./release-agent workflow run --file workflows/sample-release.json
```

## Resume

```bash
./release-agent workflow resume --file workflows/sample-release.json
```

## View current state

```bash
./release-agent workflow status --release R2026.05.01
./release-agent workflow detail --release R2026.05.01
./release-agent workflow dashboard --release R2026.05.01
```

## Export graph

```bash
./release-agent workflow graph --file workflows/sample-release.json
```

Paste the output into a Mermaid-compatible viewer.

## Important production changes to make

This is a complete working skeleton, but before production use you should customize:

1. `internal/ado/client.go` → replace `CollectWorkItems` with your WIQL query.
2. Workflow JSON → update repo names, pipeline IDs, release work item ID, deployment pipeline ID.
3. Work item fields → replace `Custom.ReleaseNotes` and `Custom.ReleaseStatus` with your actual Azure DevOps custom fields.
4. Add stronger approval model if required, for example named approvers or approval records.
5. Replace JSON state store with SQLite if you want stronger audit and concurrent access.
6. Add pipeline log collection if you want LLM failure analysis from actual logs.

## Design rule

The LLM only drafts and summarizes. The Go workflow runner controls actions, and approval gates protect all write or trigger operations.


## Rich terminal dashboard and HTML report

The CLI includes a richer terminal dashboard:

```bash
./release-agent workflow dashboard --release R2026.05.01
```

Use auto-refresh/watch mode during active release monitoring:

```bash
./release-agent workflow dashboard --release R2026.05.01 --watch --refresh 5s
```

Export a static HTML release status report:

```bash
./release-agent workflow export-status --release R2026.05.01 --out release-status-R2026.05.01.html
```

The HTML report includes:

- overall workflow state
- stage progress bars
- repository build status table
- task-level details
- current blocking item, if any

