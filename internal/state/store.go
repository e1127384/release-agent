package state

import (
	"encoding/json"
	"errors"
	"os"
	"sync"
	"time"
)

type WorkflowRun struct {
	ReleaseID    string    `json:"release_id"`
	WorkflowName string    `json:"workflow_name"`
	Status       string    `json:"status"`
	CurrentStage string    `json:"current_stage"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type TaskRun struct {
	ReleaseID    string         `json:"release_id"`
	StageName    string         `json:"stage_name"`
	TaskID       string         `json:"task_id"`
	RepoKey      string         `json:"repo_key,omitempty"`
	Status       string         `json:"status"`
	Attempt      int            `json:"attempt"`
	Output       map[string]any `json:"output,omitempty"`
	ErrorMessage string         `json:"error_message,omitempty"`
	UpdatedAt    time.Time      `json:"updated_at"`
}

type DB struct {
	WorkflowRuns map[string]WorkflowRun `json:"workflow_runs"`
	TaskRuns     []TaskRun              `json:"task_runs"`
}

type JSONStore struct {
	path string
	mu   sync.Mutex
	db   DB
}

func NewJSONStore(path string) (*JSONStore, error) {
	s := &JSONStore{path: path, db: DB{WorkflowRuns: map[string]WorkflowRun{}, TaskRuns: []TaskRun{}}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if len(b) > 0 {
		if err := json.Unmarshal(b, &s.db); err != nil {
			return nil, err
		}
		if s.db.WorkflowRuns == nil {
			s.db.WorkflowRuns = map[string]WorkflowRun{}
		}
	}
	return s, nil
}

func (s *JSONStore) SaveWorkflow(run WorkflowRun) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	run.UpdatedAt = time.Now()
	s.db.WorkflowRuns[run.ReleaseID] = run
	return s.flush()
}

func (s *JSONStore) GetWorkflow(releaseID string) (WorkflowRun, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.db.WorkflowRuns[releaseID]
	return r, ok
}

func (s *JSONStore) SaveTask(t TaskRun) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t.UpdatedAt = time.Now()
	if t.Attempt == 0 {
		t.Attempt = 1
	}
	for i, existing := range s.db.TaskRuns {
		if existing.ReleaseID == t.ReleaseID && existing.StageName == t.StageName && existing.TaskID == t.TaskID && existing.RepoKey == t.RepoKey {
			s.db.TaskRuns[i] = t
			return s.flush()
		}
	}
	s.db.TaskRuns = append(s.db.TaskRuns, t)
	return s.flush()
}

func (s *JSONStore) GetTask(releaseID, stage, taskID, repoKey string) (TaskRun, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.db.TaskRuns {
		if t.ReleaseID == releaseID && t.StageName == stage && t.TaskID == taskID && t.RepoKey == repoKey {
			return t, true
		}
	}
	return TaskRun{}, false
}

func (s *JSONStore) ListTasks(releaseID string) []TaskRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []TaskRun{}
	for _, t := range s.db.TaskRuns {
		if t.ReleaseID == releaseID {
			out = append(out, t)
		}
	}
	return out
}

func (s *JSONStore) flush() error {
	b, err := json.MarshalIndent(s.db, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, b, 0644)
}
