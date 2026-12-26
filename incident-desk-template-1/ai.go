package main

// ---------------------------------------------------------------------------
// AI gateway client — the integration point stages 3 and 4 of the tutorial
// switch on.
//
// The two summarise/triage endpoints in routes.go return HTTP 501 today. This
// file already carries a working Dibbla AI Gateway call (`summariseBody`) —
// stage 3 of the "Build it" tutorial simply calls it from handleSummarise and
// returns the result; stage 4 adds a second prompt for triage. It is modelled
// on the gateway call in expense-reporter-template-1 (main.go ExtractExpenses):
// the app's own identity authenticates (aiToken), and the gateway swaps it for
// the platform-managed Anthropic key.
//
// TODO(stage-3): call summariseBody from handleSummarise once you have the
//   incident body and aiToken(), then return {"summary": ...}.
// ---------------------------------------------------------------------------

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const incidentSummarySystemPrompt = `You are an incident-response assistant. You read the free-text body of a single infrastructure incident and write a tight, factual summary.
Respond with plain text only — two or three sentences, no markdown, no preamble.
Lead with what broke and its user impact, then the root cause if stated, then the mitigation.`

// summariseBody calls Claude through the Dibbla AI Gateway to summarise one
// incident body. authToken is the app's own identity, from aiToken; hostname is the
// incoming request host, used to attribute the call to the deployed app when
// DIBBLA_ALIAS is not set (it is, on every Dibbla deploy — the fallback is
// for local runs and older platforms).
//
// Dibbla injects DIBBLA_AI_GATEWAY_URL and DIBBLA_ALIAS into every deployed
// app, Dockerfile or dibbla.yaml alike, and the identity too, so nothing here
// needs configuring. X-Dibbla-App must be the full deployment name
// ("lumen-0ee1f995" on dibbla.app) — exactly DIBBLA_ALIAS. The short name
// you deployed with ("lumen") is not recognised; such a call still works
// but is recorded as external instead of on the app.
//
// It is wired up in stage 3 of the tutorial. It is defined now so the
// integration point is real, not invented by the reader.
func summariseBody(body, authToken, hostname string) (string, error) {
	gatewayURL := strings.TrimRight(os.Getenv("DIBBLA_AI_GATEWAY_URL"), "/")
	if gatewayURL == "" {
		gatewayURL = "https://ai.dibbla.com"
	}

	payload, _ := json.Marshal(map[string]any{
		"model":      "claude-sonnet-4-6",
		"max_tokens": 512,
		"system":     incidentSummarySystemPrompt,
		"messages": []map[string]any{
			{"role": "user", "content": body},
		},
	})

	req, err := http.NewRequest("POST", gatewayURL+"/anthropic/v1/messages", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", authToken)
	req.Header.Set("anthropic-version", "2023-06-01")

	alias := os.Getenv("DIBBLA_ALIAS")
	if alias == "" {
		alias = aliasFromHost(hostname)
	}
	if alias != "" {
		req.Header.Set("X-Dibbla-App", alias)
	}

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("ai gateway request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read ai gateway response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("ai gateway returned %d: %s", resp.StatusCode, string(respBody))
	}

	var result struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", fmt.Errorf("decode ai gateway response: %w", err)
	}
	for _, part := range result.Content {
		if part.Type == "text" {
			return strings.TrimSpace(part.Text), nil
		}
	}
	return "", fmt.Errorf("ai gateway response contained no text")
}

// aiToken is what the app shows the AI gateway: its own identity, from the file
// DIBBLA_IDENTITY_TOKEN_FILE names in every deployed app. The file is read on
// every call because Dibbla replaces the token about once an hour. On your
// own machine there is no such file, and DIBBLA_API_TOKEN is used. Never log,
// store or send it anywhere else.
func aiToken() (string, error) {
	path := os.Getenv("DIBBLA_IDENTITY_TOKEN_FILE")
	if path == "" {
		if token := os.Getenv("DIBBLA_API_TOKEN"); token != "" {
			return token, nil
		}
		return "", fmt.Errorf("no app identity: DIBBLA_IDENTITY_TOKEN_FILE is not set (on your own machine, set DIBBLA_API_TOKEN)")
	}
	token, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read app identity: %w", err)
	}
	return strings.TrimSpace(string(token)), nil
}

// aliasFromHost returns the app name from a Dibbla app host
// ("lumen-0ee1f995.dibbla.app" → "lumen-0ee1f995"), or "" for any other host.
func aliasFromHost(hostname string) string {
	host, _, _ := strings.Cut(hostname, ":")
	for _, suffix := range []string{".dibbla.app", ".dibbla.com", ".dibbla.net"} {
		if name, ok := strings.CutSuffix(host, suffix); ok && name != "" && !strings.Contains(name, ".") {
			return name
		}
	}
	return ""
}
