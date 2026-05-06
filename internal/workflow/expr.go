package workflow

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var exprRe = regexp.MustCompile(`\$\{([^}]+)\}`)

func resolveString(s string, ctx map[string]any) string {
	return exprRe.ReplaceAllStringFunc(s, func(m string) string {
		key := strings.TrimSuffix(strings.TrimPrefix(m, "${"), "}")
		v, ok := lookup(key, ctx)
		if !ok || v == nil {
			return ""
		}
		return fmt.Sprint(v)
	})
}

func resolveInt(s string, ctx map[string]any) int {
	val := resolveString(s, ctx)
	i, _ := strconv.Atoi(val)
	return i
}

func lookup(path string, ctx map[string]any) (any, bool) {
	parts := strings.Split(path, ".")
	var cur any = ctx
	for _, p := range parts {
		switch x := cur.(type) {
		case map[string]any:
			cur = x[p]
		case map[string]string:
			cur = x[p]
		case Repository:
			cur = repoField(x, p)
		case Release:
			cur = releaseField(x, p)
		case Settings:
			cur = settingsField(x, p)
		default:
			return nil, false
		}
	}
	return cur, true
}

func repoField(r Repository, p string) any {
	switch p {
	case "key":
		return r.Key
	case "ado_project":
		return r.ADOProject
	case "repo":
		return r.Repo
	case "branch":
		return r.Branch
	case "build_pipeline_id":
		return r.BuildPipelineID
	case "required":
		return r.Required
	case "requires_build_approval":
		return r.RequiresBuildApproval
	}
	return nil
}

func releaseField(r Release, p string) any {
	switch p {
	case "id":
		return r.ID
	case "release_work_item_id":
		return r.ReleaseWorkItemID
	}
	return nil
}

func settingsField(s Settings, p string) any {
	switch p {
	case "build_mode":
		return s.BuildMode
	case "monitor_interval":
		return s.MonitorInterval
	case "require_cli_approval":
		return s.RequireCLIApproval
	}
	return nil
}

func evalWhen(expr string, repo *Repository) bool {
	if expr == "" {
		return true
	}
	if repo == nil {
		return true
	}
	trim := strings.TrimSpace(expr)
	switch trim {
	case "repo.requires_build_approval == true":
		return repo.RequiresBuildApproval
	case "repo.requires_build_approval == false":
		return !repo.RequiresBuildApproval
	case "repo.required == true":
		return repo.Required
	case "repo.required == false":
		return !repo.Required
	default:
		return true
	}
}
