package workflow

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"release-agent/internal/ado"
	"release-agent/internal/approval"
	"release-agent/internal/llm"
	"release-agent/internal/state"
)

type Dependencies struct {
	ADO      *ado.Client
	LLM      *llm.Client
	Approval approval.Client
	Store    *state.JSONStore
	DryRun   bool
}

type Runner struct{ deps Dependencies }

func NewRunner(deps Dependencies) *Runner { return &Runner{deps: deps} }

func (r *Runner) Run(ctx context.Context, wf *Definition) error {
	run := state.WorkflowRun{ReleaseID: wf.Release.ID, WorkflowName: wf.Workflow.Name, Status: StatusRunning}
	_ = r.deps.Store.SaveWorkflow(run)
	contextData := map[string]any{"release": wf.Release, "settings": wf.Settings, "tasks": map[string]any{}, "work_items": []any{}}

	for _, st := range wf.Stages {
		run.CurrentStage = st.Name
		run.Status = StatusRunning
		_ = r.deps.Store.SaveWorkflow(run)
		if st.Foreach == "repositories" {
			if err := r.runRepoStage(ctx, wf, st, contextData); err != nil {
				return r.fail(wf.Release.ID, st.Name, err)
			}
		} else {
			if err := r.runTaskChain(ctx, wf, st, nil, contextData); err != nil {
				return r.fail(wf.Release.ID, st.Name, err)
			}
		}
	}
	run.Status = StatusCompleted
	run.CurrentStage = "finalize"
	_ = r.deps.Store.SaveWorkflow(run)
	fmt.Println("Workflow completed for", wf.Release.ID)
	return nil
}

func (r *Runner) fail(releaseID, stage string, err error) error {
	run, _ := r.deps.Store.GetWorkflow(releaseID)
	run.Status = StatusFailed
	run.CurrentStage = stage
	_ = r.deps.Store.SaveWorkflow(run)
	return err
}

func (r *Runner) runRepoStage(ctx context.Context, wf *Definition, st Stage, contextData map[string]any) error {
	if strings.EqualFold(st.Mode, "sequential") {
		for _, repo := range wf.Repositories {
			repo := repo
			if err := r.runTaskChain(ctx, wf, st, &repo, contextData); err != nil {
				return err
			}
		}
		return nil
	}
	var wg sync.WaitGroup
	errCh := make(chan error, len(wf.Repositories))
	for _, repo := range wf.Repositories {
		repo := repo
		wg.Add(1)
		go func() { defer wg.Done(); errCh <- r.runTaskChain(ctx, wf, st, &repo, contextData) }()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *Runner) runTaskChain(ctx context.Context, wf *Definition, st Stage, repo *Repository, contextData map[string]any) error {
	for _, task := range st.Tasks {
		repoKey := ""
		if repo != nil {
			repoKey = repo.Key
		}
		if existing, ok := r.deps.Store.GetTask(wf.Release.ID, st.Name, task.ID, repoKey); ok && existing.Status == StatusCompleted {
			mergeTaskOutput(contextData, task.ID, existing.Output)
			continue
		}
		if !evalWhen(task.When, repo) {
			_ = r.deps.Store.SaveTask(state.TaskRun{ReleaseID: wf.Release.ID, StageName: st.Name, TaskID: task.ID, RepoKey: repoKey, Status: StatusSkipped})
			continue
		}
		_ = r.deps.Store.SaveTask(state.TaskRun{ReleaseID: wf.Release.ID, StageName: st.Name, TaskID: task.ID, RepoKey: repoKey, Status: StatusRunning})
		local := cloneMap(contextData)
		if repo != nil {
			local["repo"] = *repo
		}
		out, err := r.executeTask(ctx, wf, st, task, repo, local)
		if err != nil {
			_ = r.deps.Store.SaveTask(state.TaskRun{ReleaseID: wf.Release.ID, StageName: st.Name, TaskID: task.ID, RepoKey: repoKey, Status: StatusFailed, ErrorMessage: err.Error()})
			return fmt.Errorf("%s/%s/%s failed: %w", st.Name, repoKey, task.ID, err)
		}
		_ = r.deps.Store.SaveTask(state.TaskRun{ReleaseID: wf.Release.ID, StageName: st.Name, TaskID: task.ID, RepoKey: repoKey, Status: StatusCompleted, Output: out})
		mergeTaskOutput(contextData, task.ID, out)
	}
	return nil
}

func (r *Runner) executeTask(ctx context.Context, wf *Definition, st Stage, task TaskDef, repo *Repository, data map[string]any) (map[string]any, error) {
	fmt.Printf("→ %s", task.ID)
	if repo != nil {
		fmt.Printf(" [%s]", repo.Key)
	}
	fmt.Println()
	switch task.Type {
	case "ado.validate_connection":
		if r.deps.DryRun {
			return map[string]any{"dry_run": true}, nil
		}
		return map[string]any{"ok": true}, r.deps.ADO.Validate(ctx)
	case "llm.validate_connection":
		if r.deps.DryRun {
			return map[string]any{"dry_run": true}, nil
		}
		return map[string]any{"ok": true}, r.deps.LLM.Validate(ctx)
	case "ado.collect_work_items":
		items, err := r.deps.ADO.CollectWorkItems(ctx, wf.Release.ID)
		data["work_items"] = items
		return map[string]any{"count": len(items), "items": items}, err
	case "approval.cli":
		msg := resolveString(task.Message, data)
		approved, err := r.deps.Approval.Ask(msg)
		if err != nil {
			return nil, err
		}
		if !approved {
			return nil, fmt.Errorf("approval rejected")
		}
		return map[string]any{"approved": true, "approved_at": time.Now().Format(time.RFC3339)}, nil
	case "ado.pipeline.trigger":
		pipelineID := resolveInt(task.PipelineID, data)
		branch := resolveString(task.Branch, data)
		if branch == "" && repo != nil {
			branch = repo.Branch
		}
		if r.deps.DryRun {
			return map[string]any{"run_id": 999000 + pipelineID, "pipeline_id": pipelineID, "dry_run": true}, nil
		}
		runID, err := r.deps.ADO.TriggerPipeline(ctx, pipelineID, branch, map[string]string{"release": wf.Release.ID})
		return map[string]any{"run_id": runID, "pipeline_id": pipelineID, "branch": branch}, err
	case "ado.pipeline.monitor":
		pipelineID := 0
		if repo != nil {
			pipelineID = repo.BuildPipelineID
		} else {
			pipelineID = findPipelineFromContext(data, task.RunID)
		}
		runID := resolveInt(task.RunID, data)
		interval, _ := time.ParseDuration(resolveString(task.Interval, data))
		if interval == 0 {
			interval = time.Minute
		}
		return r.monitorPipeline(ctx, pipelineID, runID, interval)
	case "ado.pipeline.collect_artifact":
		runID := resolveInt(task.RunID, data)
		return map[string]any{"artifact_name": fmt.Sprintf("artifact-run-%d", runID)}, nil
	case "llm.generate_release_notes":
		if r.deps.DryRun {
			return map[string]any{"release_notes_markdown": "# Release Notes\n\nDry run release notes."}, nil
		}
		notes, err := r.deps.LLM.GenerateReleaseNotes(ctx, r.deps.Store.ListTasks(wf.Release.ID))
		fmt.Println(notes)
		return map[string]any{"release_notes_markdown": notes}, err
	case "llm.generate_final_summary":
		if r.deps.DryRun {
			return map[string]any{"summary": "Dry run final summary."}, nil
		}
		summary, err := r.deps.LLM.GenerateFinalSummary(ctx, r.deps.Store.ListTasks(wf.Release.ID))
		fmt.Println(summary)
		return map[string]any{"summary": summary}, err
	case "ado.workitem.update", "ado.workitem.update_status":
		id := resolveInt(task.WorkItemID, data)
		fields := map[string]string{}
		for k, v := range task.Fields {
			fields[k] = resolveString(v, data)
		}
		if task.Status != "" {
			fields["Custom.ReleaseStatus"] = task.Status
		}
		if r.deps.DryRun {
			return map[string]any{"work_item_id": id, "fields": fields, "dry_run": true}, nil
		}
		return map[string]any{"work_item_id": id, "fields": fields}, r.deps.ADO.UpdateWorkItem(ctx, id, fields)
	default:
		return nil, fmt.Errorf("unknown task type: %s", task.Type)
	}
}

func (r *Runner) monitorPipeline(ctx context.Context, pipelineID, runID int, interval time.Duration) (map[string]any, error) {
	if r.deps.DryRun {
		return map[string]any{"pipeline_id": pipelineID, "run_id": runID, "status": "succeeded", "dry_run": true}, nil
	}
	for {
		run, err := r.deps.ADO.GetPipelineRun(ctx, pipelineID, runID)
		if err != nil {
			return nil, err
		}
		fmt.Printf("  pipeline %d run %d state=%s result=%s\n", pipelineID, runID, run.State, run.Result)
		if run.State == "completed" {
			if run.Result == "succeeded" {
				return map[string]any{"pipeline_id": pipelineID, "run_id": runID, "status": "succeeded"}, nil
			}
			return map[string]any{"pipeline_id": pipelineID, "run_id": runID, "status": run.Result}, fmt.Errorf("pipeline completed with result %s", run.Result)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(interval):
		}
	}
}

func mergeTaskOutput(ctx map[string]any, taskID string, out map[string]any) {
	tasks, _ := ctx["tasks"].(map[string]any)
	if tasks == nil {
		tasks = map[string]any{}
		ctx["tasks"] = tasks
	}
	tasks[taskID] = out
}
func cloneMap(in map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range in {
		out[k] = v
	}
	return out
}
func findPipelineFromContext(data map[string]any, runExpr string) int {
	// For deployment pipeline, pipeline_id is stored in trigger_deployment output.
	if strings.Contains(runExpr, "trigger_deployment") {
		if tasks, ok := data["tasks"].(map[string]any); ok {
			if t, ok := tasks["trigger_deployment"].(map[string]any); ok {
				if v, ok := t["pipeline_id"].(int); ok {
					return v
				}
				if f, ok := t["pipeline_id"].(float64); ok {
					return int(f)
				}
			}
		}
	}
	return 0
}

func (r *Runner) PrintPlan(wf *Definition) error {
	fmt.Printf("Workflow: %s (%s)\nRelease: %s\n\n", wf.Workflow.Name, wf.Workflow.Version, wf.Release.ID)
	for _, st := range wf.Stages {
		fmt.Println("Stage:", st.Name)
		if st.Foreach != "" {
			fmt.Printf("  foreach: %s mode=%s\n", st.Foreach, st.Mode)
		}
		for _, t := range st.Tasks {
			fmt.Printf("  - %s (%s)\n", t.ID, t.Type)
		}
	}
	return nil
}

func (r *Runner) PrintStatus(ctx context.Context, releaseID string, detail bool) error {
	run, ok := r.deps.Store.GetWorkflow(releaseID)
	if !ok {
		return fmt.Errorf("no workflow state found for %s", releaseID)
	}
	fmt.Printf("Release: %s\nWorkflow: %s\nOverall Status: %s\nCurrent Stage: %s\nLast Updated: %s\n\n", run.ReleaseID, run.WorkflowName, run.Status, run.CurrentStage, run.UpdatedAt.Format(time.RFC3339))
	tasks := r.deps.Store.ListTasks(releaseID)
	sort.Slice(tasks, func(i, j int) bool {
		return tasks[i].StageName+tasks[i].RepoKey+tasks[i].TaskID < tasks[j].StageName+tasks[j].RepoKey+tasks[j].TaskID
	})
	fmt.Println("Tasks")
	fmt.Println("-----")
	for _, t := range tasks {
		repo := t.RepoKey
		if repo == "" {
			repo = "-"
		}
		mark := marker(t.Status)
		fmt.Printf("%s %-14s %-16s %-28s %s\n", mark, t.StageName, repo, t.TaskID, t.Status)
		if detail && t.ErrorMessage != "" {
			fmt.Println("    error:", t.ErrorMessage)
		}
	}
	return nil
}

func marker(s string) string {
	switch s {
	case StatusCompleted:
		return "✓"
	case StatusFailed:
		return "✗"
	case StatusRunning, StatusWaitingApproval, StatusWaitingADOApproval:
		return "⏳"
	case StatusSkipped:
		return "-"
	default:
		return "○"
	}
}

func (r *Runner) Dashboard(ctx context.Context, releaseID string, refresh time.Duration) error {
	for {
		fmt.Print("\033[H\033[2J")
		_ = r.PrintStatus(ctx, releaseID, false)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(refresh):
		}
	}
}

func (r *Runner) PrintMermaid(ctx context.Context, wf *Definition) error {
	fmt.Println("flowchart TD")
	for i, st := range wf.Stages {
		fmt.Printf("  S%d[%s]\n", i, st.Name)
		if i > 0 {
			fmt.Printf("  S%d --> S%d\n", i-1, i)
		}
		for j, task := range st.Tasks {
			fmt.Printf("  S%d --> S%dT%d[%s]\n", i, i, j, task.ID)
		}
		if st.Foreach == "repositories" {
			for _, repo := range wf.Repositories {
				fmt.Printf("  S%d --> R_%s[%s repo lane]\n", i, safe(repo.Key), repo.Key)
			}
		}
	}
	return nil
}
func safe(s string) string { return strings.NewReplacer("-", "_", ".", "_").Replace(s) }
