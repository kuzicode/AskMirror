package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// A cold Pi 4 took 23 s to enumerate tools and models. Both checks share one deadline.
const preflightTimeout = 45 * time.Second

var dangerousToolsetSubstrings = []string{
	"terminal", "shell", "bash", "file", "browser", "skill",
	"memory", "delegat", "exec", "cron", "messag", "send",
	"homeassistant", "process", "python", "sandbox", "computer",
	"telegram", "slack", "discord", "hermes-cli",
}

var dangerousToolsetTokens = []string{"fs", "mcp", "ssh", "code", "web", "all", "default"}

func runPreflight(env func(string) string, client *http.Client, out io.Writer) error {
	g, err := configure(env)
	if err != nil {
		return fmt.Errorf("config invalid: %w", err)
	}
	dash, err := configureDashboard(env, g == nil)
	if err != nil {
		return fmt.Errorf("dashboard config invalid: %w", err)
	}
	printPreflightSummary(g, dash, out)
	if g == nil || g.mode != "hermes" {
		fmt.Fprintln(out, "check: ok")
		return nil
	}
	if err := verifyHermesGateway(g, parseAllowedToolsets(env("HERMES_ALLOWED_TOOLSETS")), client, out); err != nil {
		return err
	}
	fmt.Fprintln(out, "check: ok")
	return nil
}

func ensureHermesSafe(g *gateway, env func(string) string, out io.Writer) error {
	if g == nil || g.mode != "hermes" {
		return nil
	}
	return verifyHermesGateway(g, parseAllowedToolsets(env("HERMES_ALLOWED_TOOLSETS")), nil, out)
}

func verifyHermesGateway(g *gateway, allowed map[string]bool, client *http.Client, out io.Writer) error {
	if client == nil {
		client = &http.Client{
			Timeout:       preflightTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	baseURL := strings.TrimSuffix(g.chatURL, "/v1/chat/completions")
	ctx, cancel := context.WithTimeout(context.Background(), preflightTimeout)
	defer cancel()
	if err := checkHermesToolsets(ctx, client, baseURL, g.key, allowed, g.office, out); err != nil {
		return err
	}
	return checkHermesModels(ctx, client, baseURL, g, out)
}

func parseAllowedToolsets(raw string) map[string]bool {
	allowed := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		name := strings.ToLower(strings.TrimSpace(part))
		if name != "" {
			allowed[name] = true
		}
	}
	return allowed
}

func printPreflightSummary(g *gateway, dash *dashboardService, out io.Writer) {
	if g == nil {
		fmt.Fprintln(out, "mode: demo (offline)")
	} else {
		provider := g.provider
		if provider == "" {
			provider = "hermes-default"
		}
		fmt.Fprintf(out, "mode: %s (%s) host=%s model=%s", g.mode, g.label, hostOnly(g.chatURL), g.model)
		if g.mode == "hermes" {
			fmt.Fprintf(out, " provider=%s", provider)
		}
		if g.visionModel != "" {
			fmt.Fprintf(out, " vision=%s", g.visionModel)
		}
		fmt.Fprintln(out)
		if !g.voiceEnabled {
			fmt.Fprintln(out, "stt: disabled")
		} else {
			fmt.Fprintf(out, "stt: enabled host=%s model=%s", hostOnly(g.speechURL), g.speechModel)
			if g.speechLang != "" {
				fmt.Fprintf(out, " lang=%s", g.speechLang)
			}
			fmt.Fprintln(out)
		}
	}
	switch {
	case dash.disabled:
		fmt.Fprintln(out, "dashboard: off")
	case dash.demo:
		fmt.Fprintf(out, "dashboard: demo market_items=%d weather_configured=%t\n", len(dash.specs), dash.weatherCfg != nil)
	default:
		cryptoOn := false
		if mp, ok := dash.market.(*httpMarketProvider); ok {
			cryptoOn = mp.cryptoURL != ""
		}
		fmt.Fprintf(out, "dashboard: live market_items=%d crypto_enabled=%t weather_configured=%t\n",
			len(dash.specs), cryptoOn, dash.weatherCfg != nil)
	}
}

func hostOnly(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "unknown"
	}
	return u.Host
}

func hostnameOnly(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func fetchAuthorizedJSON(ctx context.Context, client *http.Client, target, key string) (any, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", target, nil)
	if err != nil {
		return nil, err
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, upstreamStatusError{code: resp.StatusCode}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, dashboardRespLimit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > dashboardRespLimit {
		return nil, errUpstreamTooLarge
	}
	var parsed any
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, errUpstreamDecode
	}
	return parsed, nil
}

func checkHermesToolsets(ctx context.Context, client *http.Client, baseURL, key string, allowed map[string]bool, office bool, out io.Writer) error {
	parsed, err := fetchAuthorizedJSON(ctx, client, baseURL+"/v1/toolsets", key)
	if err != nil {
		return fmt.Errorf("hermes /v1/toolsets check failed: %s", errorSummary(err))
	}
	enabled, recognized := extractEnabledToolsets(parsed)
	if !recognized {
		fmt.Fprintln(out, "hermes toolsets: BLOCKED unrecognized schema")
		return fmt.Errorf("unrecognized hermes /v1/toolsets response schema (fail-closed under IO2/IO3)")
	}
	if office {
		return checkOfficeTools(enabled, out)
	}
	var blocked []string
	for _, name := range enabled {
		low := strings.ToLower(strings.TrimSpace(name))
		if isDangerousToolset(low) || !allowed[low] {
			blocked = append(blocked, name)
		}
	}
	if len(blocked) > 0 {
		slices.Sort(blocked)
		fmt.Fprintf(out, "hermes toolsets: BLOCKED enabled=%s\n", strings.Join(blocked, ","))
		return fmt.Errorf("disallowed hermes toolsets enabled (violates IO2/IO3): %s", strings.Join(blocked, ", "))
	}
	if len(enabled) == 0 {
		fmt.Fprintln(out, "hermes toolsets: ok (none enabled)")
	} else {
		slices.Sort(enabled)
		fmt.Fprintf(out, "hermes toolsets: ok allowlisted=%s\n", strings.Join(enabled, ","))
	}
	return nil
}

func checkHermesModels(ctx context.Context, client *http.Client, baseURL string, g *gateway, out io.Writer) error {
	if g.provider == "" && g.model == "hermes-agent" && g.visionModel == "" {
		fmt.Fprintln(out, "hermes models: using gateway default")
		return nil
	}
	parsed, err := fetchAuthorizedJSON(ctx, client, baseURL+"/api/model/options?include_unconfigured=false", g.key)
	if err != nil {
		return fmt.Errorf("hermes /api/model/options check failed: %s", errorSummary(err))
	}
	for i, name := range []string{g.model, g.visionModel} {
		if name == "" || (name == "hermes-agent" && g.provider == "") || (i == 1 && name == g.model) {
			continue
		}
		if !modelListed(parsed, name, g.provider) {
			return fmt.Errorf("hermes model %s not found in /api/model/options for configured provider", name)
		}
		fmt.Fprintf(out, "hermes models: ok (listed %s)\n", name)
	}
	return nil
}

func modelListed(raw any, model, provider string) bool {
	switch x := raw.(type) {
	case string:
		return strings.EqualFold(strings.TrimSpace(x), model)
	case []any:
		return slices.ContainsFunc(x, func(item any) bool { return modelListed(item, model, provider) })
	case map[string]any:
		if p, ok := x["provider"]; ok && provider != "" {
			if key, valid := p.(string); !valid || !strings.EqualFold(key, provider) {
				return false
			}
		}
		if groups, found := x["providers"]; found {
			items, _ := groups.([]any)
			for _, item := range items {
				group, _ := item.(map[string]any)
				id := providerID(group)
				if id != "" && (provider == "" || strings.EqualFold(id, provider)) && modelGroupListed(group, model, provider) {
					return true
				}
			}
			return false
		}
		for _, key := range []string{"models", "options", "data", "groups"} {
			if _, found := x[key]; found {
				return modelGroupListed(x, model, provider)
			}
		}
		for _, key := range []string{"id", "model", "value"} {
			if id, ok := x[key].(string); ok && strings.EqualFold(id, model) {
				return true
			}
		}
	}
	return false
}

func providerID(group map[string]any) string {
	var id string
	for _, key := range []string{"slug", "id", "provider"} {
		if raw, present := group[key]; present {
			name, ok := raw.(string)
			if !ok || name == "" || (id != "" && !strings.EqualFold(id, name)) {
				return ""
			}
			id = name
		}
	}
	return id
}

func modelGroupListed(group map[string]any, model, provider string) bool {
	if p, ok := group["provider"].(string); ok && provider != "" && !strings.EqualFold(p, provider) {
		return false
	}
	for _, key := range []string{"models", "options", "data", "groups"} {
		if list, ok := group[key].([]any); ok && modelListed(list, model, provider) {
			return true
		}
	}
	return false
}

func isDangerousToolset(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	for _, pat := range dangerousToolsetSubstrings {
		if strings.Contains(low, pat) {
			return true
		}
	}
	tokens := strings.FieldsFunc(low, func(r rune) bool {
		return r == '_' || r == '-' || r == '.' || r == ':' || r == '/' || r == ' '
	})
	for _, tok := range tokens {
		if slices.Contains(dangerousToolsetTokens, tok) {
			return true
		}
	}
	return false
}
