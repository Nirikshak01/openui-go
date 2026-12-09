package gateway

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const (
	DefaultBaseURL = "https://api.thesys.dev/v1"
	DefaultModel   = "google/gemini-3.6-flash-free"
)

// Message represents a Chat Completions message.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Client streams Chat Completions requests against OpenUI Gateway.
type Client struct {
	APIKey     string
	BaseURL    string
	Model      string
	HTTPClient *http.Client
}

// NewClient creates a Gateway client, resolving THESYS_API_KEY from env or .env files.
func NewClient(apiKey, baseURL, model string) *Client {
	if apiKey == "" {
		apiKey = ResolveAPIKey()
	}
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	if model == "" {
		model = DefaultModel
	}
	return &Client{
		APIKey:     apiKey,
		BaseURL:    strings.TrimRight(baseURL, "/"),
		Model:      model,
		HTTPClient: &http.Client{},
	}
}

// ResolveAPIKey looks for THESYS_API_KEY in env, then .env.local / .env in cwd or parent openui-hackathon dirs.
func ResolveAPIKey() string {
	if v := strings.TrimSpace(os.Getenv("THESYS_API_KEY")); v != "" {
		return v
	}
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	candidates := []string{
		filepath.Join(cwd, ".env.local"),
		filepath.Join(cwd, ".env"),
		filepath.Join(cwd, "..", "openui.nvim", ".env"),
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates,
			filepath.Join(home, "openui-hackathon", "openui.nvim", ".env"),
			filepath.Join(home, ".env"),
		)
	}
	for _, path := range candidates {
		if v := parseDotEnv(path, "THESYS_API_KEY"); v != "" {
			return v
		}
	}
	return ""
}

func parseDotEnv(path, key string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		k := strings.TrimSpace(line[:idx])
		if k != key {
			continue
		}
		v := strings.TrimSpace(line[idx+1:])
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		if v != "" {
			return v
		}
	}
	return ""
}

type chatRequest struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
	Stream   bool      `json:"stream"`
}

type gatewayErrorEnvelope struct {
	Error *gatewayError `json:"error"`
}

type gatewayError struct {
	Message string `json:"message"`
	Type    string `json:"type"`
	Code    any    `json:"code"`
}

type sseChunk struct {
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
	} `json:"choices"`
	Error *gatewayError `json:"error"`
}

func formatGatewayError(ge *gatewayError, status int) error {
	if ge == nil {
		return fmt.Errorf("gateway error (HTTP %d)", status)
	}
	hint := ""
	switch ge.Type {
	case "limit_exceeded":
		hint = " (see https://console.thesys.dev/limits or Plans/Credits)"
	case "promotion_blocked":
		hint = " (free-model allowance reached; see https://console.thesys.dev/byok)"
	case "insufficient_balance", "org_blocked", "org_inactive", "enrollment_incomplete":
		hint = " (check billing at https://console.thesys.dev/credits)"
	case "invalid_api_key", "authentication_error", "permission_error":
		hint = " (run `npx @openuidev/cli@latest generate-api-key` or visit https://console.thesys.dev/keys)"
	default:
		if strings.HasPrefix(ge.Type, "byok_") {
			hint = " (check provider key at https://console.thesys.dev/byok)"
		} else if status == 401 || status == 403 {
			hint = " (run `npx @openuidev/cli@latest generate-api-key`)"
		}
	}
	t := ge.Type
	if t == "" {
		t = fmt.Sprintf("HTTP %d", status)
	}
	return fmt.Errorf("[%s] %s%s", t, ge.Message, hint)
}

// StreamChat streams deltas from OpenUI Gateway Chat Completions SSE.
func (c *Client) StreamChat(ctx context.Context, messages []Message, onDelta func(string)) error {
	if strings.TrimSpace(c.APIKey) == "" {
		return fmt.Errorf("THESYS_API_KEY not found. Run `npx @openuidev/cli@latest generate-api-key`, export THESYS_API_KEY, or run `openui-go demo` offline")
	}

	bodyBytes, err := json.Marshal(chatRequest{
		Model:    c.Model,
		Messages: messages,
		Stream:   true,
	})
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(bodyBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
		var env gatewayErrorEnvelope
		if json.Unmarshal(raw, &env) == nil && env.Error != nil {
			return formatGatewayError(env.Error, resp.StatusCode)
		}
		return fmt.Errorf("gateway HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		payload := line[len("data: "):]
		if payload == "[DONE]" {
			return nil
		}
		var chunk sseChunk
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			continue
		}
		if chunk.Error != nil {
			return formatGatewayError(chunk.Error, resp.StatusCode)
		}
		if len(chunk.Choices) > 0 && chunk.Choices[0].Delta.Content != "" {
			onDelta(chunk.Choices[0].Delta.Content)
		}
	}
	return scanner.Err()
}
