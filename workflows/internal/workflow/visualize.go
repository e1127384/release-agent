package workflow

import (
	"context"
	"fmt"
	"html"
	"os"
	"sort"
	"strings"
	"time"

	"release-agent/internal/state"
)

type stageSummary struct {
	Name      string
	Status    string
	Progress  int
	Completed int
	Total     int
}

type repoSummary struct {
	Key        string
	Branch     string
	PipelineID int
	RunID      int
	Status     string
	Action     string
}

func (r *Runner) PrintRichDashboard(ctx context.Context, releaseID string, refresh time.Duration, watch bool) error {
	for {
		fmt.Print("\033[H\033[2J")
		if err := r.renderDashboardOnce(releaseID); err != nil {
			return err
		}
		if !watch {
			return nil
		}
		fmt.Printf("\nAuto-refresh: every %s. Press Ctrl+C to exit.\n", refresh)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(refresh):
		}
	}
}

func (r *Runner) renderDashboardOnce(releaseID string) error {
	run, ok := r.deps.Store.GetWorkflow(releaseID)
	if !ok {
		return fmt.Errorf("no workflow state found for %s", releaseID)
	}
	tasks := r.deps.Store.ListTasks(releaseID)
	stages := buildStageSummaries(tasks)
	repos := buildRepoSummaries(tasks)

	fmt.Println("┌──────────────────────────────────────────────────────────────┐")
	fmt.Printf("│ Release %-52s │\n", trimPad(run.ReleaseID, 52))
	fmt.Printf("│ Workflow %-51s │\n", trimPad(run.WorkflowName, 51))
	fmt.Printf("│ Status %-53s │\n", trimPad(coloredStatus(run.Status), 53))
	fmt.Printf("│ Current Stage %-46s │\n", trimPad(run.CurrentStage, 46))
	fmt.Printf("│ Updated %-52s │\n", trimPad(run.UpdatedAt.Format(time.RFC3339), 52))
	fmt.Println("└──────────────────────────────────────────────────────────────┘")

	fmt.Println("\nProgress")
	for _, s := range stages {
		fmt.Printf("%-16s %s %3d%%  %s (%d/%d)\n", s.Name, progressBar(s.Progress, 24), s.Progress, s.Status, s.Completed, s.Total)
	}

	fmt.Println("\nRepository Builds")
	if len(repos) == 0 {
		fmt.Println("No repository build state found yet.")
	} else {
		fmt.Println("┌─────────────────┬──────────────────────┬─────────────┬──────────────────────┬──────────────────────────┐")
		fmt.Println("│ Repository      │ Branch               │ Run ID      │ Status               │ Action                   │")
		fmt.Println("├─────────────────┼──────────────────────┼─────────────┼──────────────────────┼──────────────────────────┤")
		for _, repo := range repos {
			fmt.Printf("│ %-15s │ %-20s │ %-11s │ %-20s │ %-24s │\n", trim(repo.Key, 15), trim(repo.Branch, 20), trim(fmt.Sprintf("%d", repo.RunID), 11), trim(repo.Status, 20), trim(repo.Action, 24))
		}
		fmt.Println("└─────────────────┴──────────────────────┴─────────────┴──────────────────────┴──────────────────────────┘")
	}

	blocker := blockingItem(tasks)
	if blocker != "" {
		fmt.Println("\nBlocking")
		fmt.Println(blocker)
	}
	return nil
}

func (r *Runner) ExportHTMLStatus(ctx context.Context, releaseID, outPath string) error {
	run, ok := r.deps.Store.GetWorkflow(releaseID)
	if !ok {
		return fmt.Errorf("no workflow state found for %s", releaseID)
	}
	tasks := r.deps.Store.ListTasks(releaseID)
	stages := buildStageSummaries(tasks)
	repos := buildRepoSummaries(tasks)

	var b strings.Builder
	b.WriteString("<!doctype html><html><head><meta charset=\"utf-8\"><title>Release Status</title>")
	b.WriteString(`<style>
body{font-family:Arial,Helvetica,sans-serif;margin:32px;background:#f7f7f8;color:#1f2328}.card{background:white;border:1px solid #ddd;border-radius:12px;padding:20px;margin-bottom:20px;box-shadow:0 1px 4px rgba(0,0,0,.06)}h1,h2{margin-top:0}.badge{display:inline-block;padding:4px 10px;border-radius:999px;font-size:12px;font-weight:700}.COMPLETED{background:#dcfce7;color:#166534}.FAILED{background:#fee2e2;color:#991b1b}.RUNNING{background:#dbeafe;color:#1e40af}.WAITING_APPROVAL,.WAITING_ADO_APPROVAL{background:#fef3c7;color:#92400e}.PENDING{background:#e5e7eb;color:#374151}.SKIPPED{background:#f3f4f6;color:#6b7280}table{border-collapse:collapse;width:100%;background:white}th,td{border-bottom:1px solid #e5e7eb;text-align:left;padding:10px}th{background:#f3f4f6}.bar{height:12px;background:#e5e7eb;border-radius:999px;overflow:hidden}.fill{height:12px;background:#111827}.muted{color:#6b7280}.mono{font-family:ui-monospace,SFMono-Regular,Menlo,Monaco,Consolas,monospace}</style>`)
	b.WriteString("</head><body>")
	b.WriteString("<div class=\"card\">")
	b.WriteString("<h1>Release " + html.EscapeString(run.ReleaseID) + "</h1>")
	b.WriteString("<p><strong>Workflow:</strong> " + html.EscapeString(run.WorkflowName) + "</p>")
	b.WriteString("<p><strong>Status:</strong> " + statusBadge(run.Status) + "</p>")
	b.WriteString("<p><strong>Current Stage:</strong> " + html.EscapeString(run.CurrentStage) + "</p>")
	b.WriteString("<p class=\"muted\">Generated at " + html.EscapeString(time.Now().Format(time.RFC3339)) + "; state updated at " + html.EscapeString(run.UpdatedAt.Format(time.RFC3339)) + "</p>")
	b.WriteString("</div>")

	b.WriteString("<div class=\"card\"><h2>Stage Progress</h2><table><tr><th>Stage</th><th>Status</th><th>Progress</th><th>Tasks</th></tr>")
	for _, s := range stages {
		b.WriteString("<tr><td>" + html.EscapeString(s.Name) + "</td><td>" + statusBadge(s.Status) + "</td><td><div class=\"bar\"><div class=\"fill\" style=\"width:" + fmt.Sprintf("%d", s.Progress) + "%\"></div></div> " + fmt.Sprintf("%d%%", s.Progress) + "</td><td>" + fmt.Sprintf("%d/%d", s.Completed, s.Total) + "</td></tr>")
	}
	b.WriteString("</table></div>")

	b.WriteString("<div class=\"card\"><h2>Repository Builds</h2>")
	if len(repos) == 0 {
		b.WriteString("<p>No repository build state found yet.</p>")
	} else {
		b.WriteString("<table><tr><th>Repository</th><th>Branch</th><th>Pipeline</th><th>Run</th><th>Status</th><th>Action</th></tr>")
		for _, repo := range repos {
			b.WriteString("<tr><td>" + html.EscapeString(repo.Key) + "</td><td class=\"mono\">" + html.EscapeString(repo.Branch) + "</td><td>" + fmt.Sprintf("%d", repo.PipelineID) + "</td><td>" + fmt.Sprintf("%d", repo.RunID) + "</td><td>" + statusBadge(repo.Status) + "</td><td>" + html.EscapeString(repo.Action) + "</td></tr>")
		}
		b.WriteString("</table>")
	}
	b.WriteString("</div>")

	b.WriteString("<div class=\"card\"><h2>Task Details</h2><table><tr><th>Stage</th><th>Repo</th><th>Task</th><th>Status</th><th>Error</th></tr>")
	sortTasks(tasks)
	for _, t := range tasks {
		repo := t.RepoKey
		if repo == "" {
			repo = "-"
		}
		b.WriteString("<tr><td>" + html.EscapeString(t.StageName) + "</td><td>" + html.EscapeString(repo) + "</td><td>" + html.EscapeString(t.TaskID) + "</td><td>" + statusBadge(t.Status) + "</td><td>" + html.EscapeString(t.ErrorMessage) + "</td></tr>")
	}
	b.WriteString("</table></div>")

	if blocker := blockingItem(tasks); blocker != "" {
		b.WriteString("<div class=\"card\"><h2>Blocking Item</h2><p>" + html.EscapeString(blocker) + "</p></div>")
	}
	b.WriteString("</body></html>")

	if outPath == "" {
		outPath = fmt.Sprintf("release-status-%s.html", sanitizeFileName(releaseID))
	}
	if err := os.WriteFile(outPath, []byte(b.String()), 0644); err != nil {
		return err
	}
	fmt.Println("HTML status report written to", outPath)
	return nil
}

func buildStageSummaries(tasks []state.TaskRun) []stageSummary {
	order := []string{}
	m := map[string][]state.TaskRun{}
	for _, t := range tasks {
		if _, ok := m[t.StageName]; !ok {
			order = append(order, t.StageName)
		}
		m[t.StageName] = append(m[t.StageName], t)
	}
	out := []stageSummary{}
	for _, name := range order {
		list := m[name]
		completed := 0
		status := StatusPending
		for _, t := range list {
			switch t.Status {
			case StatusFailed:
				status = StatusFailed
			case StatusRunning:
				if status != StatusFailed {
					status = StatusRunning
				}
			case StatusWaitingApproval, StatusWaitingADOApproval:
				if status != StatusFailed && status != StatusRunning {
					status = t.Status
				}
			case StatusCompleted, StatusSkipped:
				completed++
			}
		}
		if completed == len(list) && len(list) > 0 {
			status = StatusCompleted
		}
		progress := 0
		if len(list) > 0 {
			progress = completed * 100 / len(list)
		}
		out = append(out, stageSummary{Name: name, Status: status, Progress: progress, Completed: completed, Total: len(list)})
	}
	return out
}

func buildRepoSummaries(tasks []state.TaskRun) []repoSummary {
	m := map[string]*repoSummary{}
	for _, t := range tasks {
		if t.RepoKey == "" {
			continue
		}
		rs := m[t.RepoKey]
		if rs == nil {
			rs = &repoSummary{Key: t.RepoKey, Status: StatusPending, Action: "Pending"}
			m[t.RepoKey] = rs
		}
		if branch, ok := t.Output["branch"].(string); ok && branch != "" {
			rs.Branch = branch
		}
		if pid, ok := asInt(t.Output["pipeline_id"]); ok && pid != 0 {
			rs.PipelineID = pid
		}
		if runID, ok := asInt(t.Output["run_id"]); ok && runID != 0 {
			rs.RunID = runID
		}
		if t.TaskID == "monitor_repo_build" || strings.Contains(t.TaskID, "monitor") {
			rs.Status = t.Status
			if s, ok := t.Output["status"].(string); ok && s != "" {
				rs.Status = strings.ToUpper(s)
			}
		}
		if t.Status == StatusFailed {
			rs.Status = StatusFailed
			rs.Action = "Manual intervention"
		}
		if rs.Status == StatusCompleted || rs.Status == "SUCCEEDED" {
			rs.Action = "Ready"
		}
		if rs.Status == StatusRunning {
			rs.Action = "Monitoring"
		}
		if strings.Contains(rs.Status, "WAITING") {
			rs.Action = "Approval required"
		}
	}
	keys := []string{}
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := []repoSummary{}
	for _, k := range keys {
		out = append(out, *m[k])
	}
	return out
}

func sortTasks(tasks []state.TaskRun) {
	sort.Slice(tasks, func(i, j int) bool {
		return tasks[i].StageName+tasks[i].RepoKey+tasks[i].TaskID < tasks[j].StageName+tasks[j].RepoKey+tasks[j].TaskID
	})
}

func blockingItem(tasks []state.TaskRun) string {
	for _, t := range tasks {
		if t.Status == StatusFailed {
			part := t.StageName + "/" + t.TaskID
			if t.RepoKey != "" {
				part = t.StageName + "/" + t.RepoKey + "/" + t.TaskID
			}
			if t.ErrorMessage != "" {
				return part + " failed: " + t.ErrorMessage
			}
			return part + " failed"
		}
		if t.Status == StatusWaitingADOApproval {
			return fmt.Sprintf("%s/%s is waiting for Azure DevOps approval.", t.RepoKey, t.TaskID)
		}
		if t.Status == StatusWaitingApproval {
			return fmt.Sprintf("%s/%s is waiting for CLI approval.", t.RepoKey, t.TaskID)
		}
	}
	return ""
}

func progressBar(pct, width int) string {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	filled := pct * width / 100
	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
}

func coloredStatus(s string) string { return s }
func trim(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n <= 1 {
		return s[:n]
	}
	return s[:n-1] + "…"
}
func trimPad(s string, n int) string {
	s = trim(s, n)
	if len(s) < n {
		return s + strings.Repeat(" ", n-len(s))
	}
	return s
}
func asInt(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case int64:
		return int(x), true
	case float64:
		return int(x), true
	case float32:
		return int(x), true
	default:
		return 0, false
	}
}
func statusBadge(s string) string {
	cls := html.EscapeString(strings.ToUpper(s))
	return `<span class="badge ` + cls + `">` + html.EscapeString(s) + `</span>`
}
func sanitizeFileName(s string) string {
	return strings.NewReplacer("/", "-", "\\", "-", ":", "-", " ", "-").Replace(s)
}
