package ado

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type Client struct {
	OrgURL  string
	Project string
	PAT     string
	HTTP    *http.Client
}

type PipelineRun struct {
	ID     int    `json:"id"`
	State  string `json:"state"`
	Result string `json:"result"`
	URL    string `json:"url"`
}

func NewClientFromEnv() *Client {
	return &Client{OrgURL: strings.TrimRight(os.Getenv("AZDO_ORG_URL"), "/"), Project: os.Getenv("AZDO_PROJECT"), PAT: os.Getenv("AZDO_PAT"), HTTP: &http.Client{Timeout: 30 * time.Second}}
}

func (c *Client) Validate(ctx context.Context) error {
	if c.OrgURL == "" || c.Project == "" || c.PAT == "" {
		return fmt.Errorf("AZDO_ORG_URL, AZDO_PROJECT and AZDO_PAT are required")
	}
	return nil
}

func (c *Client) TriggerPipeline(ctx context.Context, pipelineID int, branch string, variables map[string]string) (int, error) {
	body := map[string]any{"resources": map[string]any{"repositories": map[string]any{"self": map[string]any{"refName": branch}}}}
	if len(variables) > 0 {
		vars := map[string]any{}
		for k, v := range variables {
			vars[k] = map[string]string{"value": v}
		}
		body["variables"] = vars
	}
	var out PipelineRun
	err := c.do(ctx, http.MethodPost, fmt.Sprintf("/_apis/pipelines/%d/runs?api-version=7.1", pipelineID), body, &out, "application/json")
	return out.ID, err
}

func (c *Client) GetPipelineRun(ctx context.Context, pipelineID, runID int) (PipelineRun, error) {
	var out PipelineRun
	err := c.do(ctx, http.MethodGet, fmt.Sprintf("/_apis/pipelines/%d/runs/%d?api-version=7.1", pipelineID, runID), nil, &out, "application/json")
	return out, err
}

func (c *Client) UpdateWorkItem(ctx context.Context, id int, fields map[string]string) error {
	patch := []map[string]string{}
	for k, v := range fields {
		patch = append(patch, map[string]string{"op": "add", "path": "/fields/" + k, "value": v})
	}
	return c.do(ctx, http.MethodPatch, fmt.Sprintf("/_apis/wit/workitems/%d?api-version=7.1", id), patch, nil, "application/json-patch+json")
}

func (c *Client) CollectWorkItems(ctx context.Context, releaseID string) ([]map[string]any, error) {
	// Placeholder: adapt WIQL to your process. This returns an empty slice if you have not configured WIQL yet.
	return []map[string]any{{"release": releaseID, "note": "Replace CollectWorkItems with WIQL matching your process"}}, nil
}

func (c *Client) do(ctx context.Context, method, apiPath string, payload any, out any, contentType string) error {
	if err := c.Validate(ctx); err != nil {
		return err
	}
	var body io.Reader
	if payload != nil {
		b, _ := json.Marshal(payload)
		body = bytes.NewReader(b)
	}
	url := c.OrgURL + "/" + c.Project + apiPath
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(":"+c.PAT)))
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("ado %s %s failed: %s: %s", method, apiPath, resp.Status, string(b))
	}
	if out != nil && len(b) > 0 {
		return json.Unmarshal(b, out)
	}
	return nil
}
