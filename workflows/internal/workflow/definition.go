package workflow

import (
	"encoding/json"
	"os"
)

type Definition struct {
	Workflow     WorkflowMeta `json:"workflow"`
	Release      Release      `json:"release"`
	Settings     Settings     `json:"settings"`
	Repositories []Repository `json:"repositories"`
	Stages       []Stage      `json:"stages"`
}

type WorkflowMeta struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type Release struct {
	ID                string `json:"id"`
	ReleaseWorkItemID int    `json:"release_work_item_id"`
}

type Settings struct {
	BuildMode          string `json:"build_mode"`
	MonitorInterval    string `json:"monitor_interval"`
	RequireCLIApproval bool   `json:"require_cli_approval"`
}

type Repository struct {
	Key                   string `json:"key"`
	ADOProject            string `json:"ado_project"`
	Repo                  string `json:"repo"`
	Branch                string `json:"branch"`
	BuildPipelineID       int    `json:"build_pipeline_id"`
	Required              bool   `json:"required"`
	RequiresBuildApproval bool   `json:"requires_build_approval"`
}

type Stage struct {
	Name      string    `json:"name"`
	Mode      string    `json:"mode"`
	Foreach   string    `json:"foreach"`
	DependsOn []string  `json:"depends_on"`
	Tasks     []TaskDef `json:"tasks"`
}

type TaskDef struct {
	ID         string            `json:"id"`
	Type       string            `json:"type"`
	When       string            `json:"when"`
	Message    string            `json:"message"`
	PipelineID string            `json:"pipeline_id"`
	Branch     string            `json:"branch"`
	RunID      string            `json:"run_id"`
	Interval   string            `json:"interval"`
	WorkItemID string            `json:"work_item_id"`
	Fields     map[string]string `json:"fields"`
	Status     string            `json:"status"`
}

func LoadDefinition(path string) (*Definition, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var d Definition
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, err
	}
	if d.Settings.BuildMode == "" {
		d.Settings.BuildMode = "parallel"
	}
	if d.Settings.MonitorInterval == "" {
		d.Settings.MonitorInterval = "5m"
	}
	return &d, nil
}

const SampleJSON = `{
  "workflow": {"name": "standard-multi-repo-release", "version": "1.0"},
  "release": {"id": "R2026.05.01", "release_work_item_id": 123456},
  "settings": {"build_mode": "parallel", "monitor_interval": "1m", "require_cli_approval": true},
  "repositories": [
    {"key": "order-service", "ado_project": "TradingPlatform", "repo": "order-service", "branch": "release/R2026.05.01", "build_pipeline_id": 101, "required": true, "requires_build_approval": true},
    {"key": "pricing-service", "ado_project": "TradingPlatform", "repo": "pricing-service", "branch": "release/R2026.05.01", "build_pipeline_id": 102, "required": true, "requires_build_approval": true},
    {"key": "reporting-ui", "ado_project": "TradingPlatform", "repo": "reporting-ui", "branch": "release/R2026.05.01", "build_pipeline_id": 103, "required": false, "requires_build_approval": false}
  ],
  "stages": [
    {"name": "prepare", "tasks": [
      {"id": "validate_ado", "type": "ado.validate_connection"},
      {"id": "validate_llm", "type": "llm.validate_connection"},
      {"id": "collect_work_items", "type": "ado.collect_work_items"}
    ]},
    {"name": "build", "mode": "parallel", "foreach": "repositories", "tasks": [
      {"id": "repo_cli_approval", "type": "approval.cli", "when": "repo.requires_build_approval == true", "message": "Approve build trigger for ${repo.key}?"},
      {"id": "trigger_repo_build", "type": "ado.pipeline.trigger", "pipeline_id": "${repo.build_pipeline_id}", "branch": "${repo.branch}"},
      {"id": "monitor_repo_build", "type": "ado.pipeline.monitor", "run_id": "${tasks.trigger_repo_build.run_id}", "interval": "${settings.monitor_interval}"},
      {"id": "collect_artifact", "type": "ado.pipeline.collect_artifact", "run_id": "${tasks.trigger_repo_build.run_id}"}
    ]},
    {"name": "release_notes", "depends_on": ["build"], "tasks": [
      {"id": "generate_release_notes", "type": "llm.generate_release_notes"},
      {"id": "approve_release_notes", "type": "approval.cli", "message": "Approve generated release notes?"},
      {"id": "update_release_work_item", "type": "ado.workitem.update", "work_item_id": "${release.release_work_item_id}", "fields": {"Custom.ReleaseNotes": "${tasks.generate_release_notes.release_notes_markdown}", "Custom.ReleaseStatus": "Ready for Deployment"}}
    ]},
    {"name": "deploy", "depends_on": ["release_notes"], "tasks": [
      {"id": "approve_deployment", "type": "approval.cli", "message": "Approve deployment pipeline trigger?"},
      {"id": "trigger_deployment", "type": "ado.pipeline.trigger", "pipeline_id": "201"},
      {"id": "monitor_deployment", "type": "ado.pipeline.monitor", "run_id": "${tasks.trigger_deployment.run_id}", "interval": "${settings.monitor_interval}"}
    ]},
    {"name": "finalize", "depends_on": ["deploy"], "tasks": [
      {"id": "update_release_status", "type": "ado.workitem.update", "work_item_id": "${release.release_work_item_id}", "fields": {"Custom.ReleaseStatus": "Released"}},
      {"id": "generate_final_summary", "type": "llm.generate_final_summary"}
    ]}
  ]
}`
