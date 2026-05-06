package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type Client struct {
	BaseURL, Model, APIKey string
	HTTP                   *http.Client
}

func NewClientFromEnv() *Client {
	return &Client{BaseURL: strings.TrimRight(os.Getenv("LLM_BASE_URL"), "/"), Model: os.Getenv("LLM_MODEL"), APIKey: os.Getenv("LLM_API_KEY"), HTTP: &http.Client{Timeout: 90 * time.Second}}
}

func (c *Client) Validate(ctx context.Context) error {
	if c.BaseURL == "" || c.Model == "" {
		return fmt.Errorf("LLM_BASE_URL and LLM_MODEL are required")
	}
	return nil
}

func (c *Client) GenerateReleaseNotes(ctx context.Context, input any) (string, error) {
	prompt := "Create concise release notes in Markdown from this structured release data. Group by repository, features, fixes, risks, known issues, and deployment notes. Do not invent facts.\n\nDATA:\n" + toJSON(input)
	return c.chat(ctx, prompt)
}

func (c *Client) GenerateFinalSummary(ctx context.Context, input any) (string, error) {
	prompt := "Create a final release summary in Markdown from this workflow state. Include completed stages, repos, deployment result, and action items.\n\nDATA:\n" + toJSON(input)
	return c.chat(ctx, prompt)
}

func (c *Client) SummarizeFailure(ctx context.Context, input any) (string, error) {
	prompt := "Summarize this pipeline failure in plain language and suggest safe next steps. Do not assume missing facts.\n\nDATA:\n" + toJSON(input)
	return c.chat(ctx, prompt)
}

func (c *Client) chat(ctx context.Context, prompt string) (string, error) {
	if err := c.Validate(ctx); err != nil {
		return "", err
	}
	payload := map[string]any{"model": c.Model, "messages": []map[string]string{{"role": "system", "content": "You assist release managers. Return useful Markdown only."}, {"role": "user", "content": prompt}}, "temperature": 0.2}
	b, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", fmt.Errorf("llm request failed: %s: %s", resp.Status, string(rb))
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(rb, &out); err != nil {
		return "", err
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("llm returned no choices")
	}
	return out.Choices[0].Message.Content, nil
}

func toJSON(v any) string { b, _ := json.MarshalIndent(v, "", "  "); return string(b) }
