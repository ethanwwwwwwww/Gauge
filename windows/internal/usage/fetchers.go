package usage

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type ClaudeCredential struct {
	Token     string
	ExpiresAt *time.Time
}

func ReadClaudeCredential() *ClaudeCredential {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	candidates := []string{
		filepath.Join(home, ".claude", ".credentials.json"),
		filepath.Join(home, ".claude", "credentials.json"),
	}
	if appData := os.Getenv("APPDATA"); appData != "" {
		candidates = append(candidates, filepath.Join(appData, "Claude", "credentials.json"))
	}
	for _, p := range candidates {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if cred := parseClaudeCredentialJSON(data); cred != nil {
			return cred
		}
	}
	if runtime.GOOS == "darwin" {
		out, err := exec.Command("/usr/bin/security", "find-generic-password", "-s", "Claude Code-credentials", "-w").Output()
		if err == nil {
			if cred := parseClaudeCredentialJSON(out); cred != nil {
				return cred
			}
		}
	}
	return nil
}

func parseClaudeCredentialJSON(data []byte) *ClaudeCredential {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	oauth, ok := raw["claudeAiOauth"].(map[string]any)
	if !ok {
		return nil
	}
	token, _ := oauth["accessToken"].(string)
	if token == "" {
		return nil
	}
	var exp *time.Time
	if ms, ok := oauth["expiresAt"].(float64); ok && ms > 0 {
		t := time.UnixMilli(int64(ms))
		exp = &t
	}
	return &ClaudeCredential{Token: token, ExpiresAt: exp}
}

type CodexCredential struct {
	AccessToken string
	AccountID   string
}

func ReadCodexCredential() *CodexCredential {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(home, ".codex", "auth.json"))
	if err != nil {
		return nil
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	tokens, _ := raw["tokens"].(map[string]any)
	token, _ := tokens["access_token"].(string)
	if token == "" {
		token, _ = raw["access_token"].(string)
	}
	if token == "" {
		return nil
	}
	accID, _ := tokens["account_id"].(string)
	if accID == "" {
		accID, _ = raw["account_id"].(string)
	}
	return &CodexCredential{AccessToken: token, AccountID: accID}
}

func FindAgyBinary() string {
	if p, err := exec.LookPath("agy"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	var candidates []string
	if runtime.GOOS == "windows" {
		localAppData := os.Getenv("LOCALAPPDATA")
		appData := os.Getenv("APPDATA")
		candidates = []string{
			filepath.Join(home, ".local", "bin", "agy.exe"),
			filepath.Join(home, ".local", "bin", "agy.cmd"),
			filepath.Join(localAppData, "Programs", "agy", "agy.exe"),
			filepath.Join(localAppData, "agy", "agy.exe"),
			filepath.Join(appData, "npm", "agy.cmd"),
		}
	} else {
		candidates = []string{
			filepath.Join(home, ".local", "bin", "agy"),
			"/opt/homebrew/bin/agy",
			"/usr/local/bin/agy",
			"/usr/bin/agy",
		}
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

func FetchClaudeUsage(ctx context.Context, client *http.Client, token string) (*ClaudeUsageResponse, *FetchError, int) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.anthropic.com/api/oauth/usage", nil)
	if err != nil {
		return nil, &FetchError{Kind: "network", Message: "网络错误：" + err.Error()}, 0
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("anthropic-beta", "oauth-2025-04-20")

	resp, err := client.Do(req)
	if err != nil {
		return nil, &FetchError{Kind: "network", Message: "网络错误：" + err.Error()}, 0
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests {
		retryAfter := 300.0
		if h := resp.Header.Get("retry-after"); h != "" {
			if v, err := strconv.ParseFloat(strings.TrimSpace(h), 64); err == nil && v > 0 {
				retryAfter = v
			}
		}
		until := time.Now().Add(time.Duration(retryAfter+5) * time.Second)
		mins := int(time.Until(until).Minutes())
		if mins < 0 {
			mins = 0
		}
		return nil, &FetchError{
			Kind:    "rate_limited",
			Message: fmt.Sprintf("接口限流，约 %d 分钟后重试", mins+1),
			Until:   until,
		}, resp.StatusCode
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, &FetchError{
			Kind:    "unauthorized",
			Message: "凭证已过期 — 打开一次 Claude Code 即可刷新",
		}, resp.StatusCode
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &FetchError{
			Kind:    "http",
			Message: fmt.Sprintf("接口错误 (HTTP %d)", resp.StatusCode),
		}, resp.StatusCode
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, &FetchError{Kind: "network", Message: "网络错误：" + err.Error()}, resp.StatusCode
	}
	var parsed ClaudeUsageResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, &FetchError{Kind: "parse", Message: "响应解析失败"}, resp.StatusCode
	}
	return &parsed, nil, resp.StatusCode
}

func FetchCodexUsage(ctx context.Context, client *http.Client, cred *CodexCredential) (*CodexUsageResponse, *FetchError, int) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://chatgpt.com/backend-api/wham/usage", nil)
	if err != nil {
		return nil, &FetchError{Kind: "network", Message: "网络错误：" + err.Error()}, 0
	}
	req.Header.Set("Authorization", "Bearer "+cred.AccessToken)
	if cred.AccountID != "" {
		req.Header.Set("ChatGPT-Account-Id", cred.AccountID)
	}
	req.Header.Set("User-Agent", "codex-cli")

	resp, err := client.Do(req)
	if err != nil {
		return nil, &FetchError{Kind: "network", Message: "网络错误：" + err.Error()}, 0
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests {
		retryAfter := 300.0
		if h := resp.Header.Get("retry-after"); h != "" {
			if v, err := strconv.ParseFloat(strings.TrimSpace(h), 64); err == nil && v > 0 {
				retryAfter = v
			}
		}
		until := time.Now().Add(time.Duration(retryAfter+5) * time.Second)
		mins := int(time.Until(until).Minutes())
		if mins < 0 {
			mins = 0
		}
		return nil, &FetchError{
			Kind:    "rate_limited",
			Message: fmt.Sprintf("接口限流，约 %d 分钟后重试", mins+1),
			Until:   until,
		}, resp.StatusCode
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, &FetchError{
			Kind:    "unauthorized",
			Message: "凭证已过期 — 打开一次 Codex 即可刷新",
		}, resp.StatusCode
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &FetchError{
			Kind:    "http",
			Message: fmt.Sprintf("接口错误 (HTTP %d)", resp.StatusCode),
		}, resp.StatusCode
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, &FetchError{Kind: "network", Message: "网络错误：" + err.Error()}, resp.StatusCode
	}
	var parsed CodexUsageResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, &FetchError{Kind: "parse", Message: "响应解析失败"}, resp.StatusCode
	}
	return &parsed, nil, resp.StatusCode
}

func RunAgyUsage(ctx context.Context) (*AntigravityUsageResponse, *FetchError) {
	bin := FindAgyBinary()
	if bin == "" {
		return nil, &FetchError{Kind: "not_installed", Message: "未找到 agy 可执行文件"}
	}
	tctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	cmd := exec.CommandContext(tctx, bin, "usage", "--json")
	hideConsoleWindow(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if tctx.Err() == context.DeadlineExceeded {
		return nil, &FetchError{Kind: "network", Message: "网络错误：agy usage 超时"}
	}
	if err != nil {
		lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
		msg := strings.TrimSpace(lines[len(lines)-1])
		if msg == "" {
			msg = err.Error()
		}
		return nil, &FetchError{Kind: "command_failed", Message: "命令失败：" + msg}
	}

	raw := stdout.Bytes()
	if idx := bytes.IndexByte(raw, '{'); idx >= 0 {
		raw = raw[idx:]
	}
	var parsed AntigravityUsageResponse
	if err := json.Unmarshal(raw, &parsed); err != nil || (parsed.Status != "SUCCESS" && len(parsed.Groups()) == 0) {
		return nil, &FetchError{Kind: "parse", Message: "响应解析失败"}
	}
	return &parsed, nil
}
