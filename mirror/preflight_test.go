package main

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestColdGatewaySharesOnePreflightDeadline(t *testing.T) {
	var deadline time.Time
	client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		d, ok := r.Context().Deadline()
		if !ok || time.Until(d) < 25*time.Second || time.Until(d) > 45*time.Second {
			t.Fatal("preflight must cover cold Pi startup and remain bounded")
		}
		switch r.URL.Path {
		case "/v1/toolsets":
			deadline = d
			return response(200, `{"toolsets":[]}`)
		case "/api/model/options":
			if deadline.IsZero() || !deadline.Equal(d) {
				t.Fatal("model lookup must share the toolset deadline")
			}
			return response(200, `{"models":[]}`)
		}
		t.Fatal("unexpected request")
		return nil, nil
	})}
	g := &gateway{chatURL: "http://127.0.0.1:8642/v1/chat/completions", model: "deepseek-flash"}
	if err := verifyHermesGateway(g, nil, client, new(bytes.Buffer)); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("unlisted model must still be blocked: %v", err)
	}
}

func TestPreflightRequiresCompleteToolsetsAndModels(t *testing.T) {
	const none = `{"toolsets":[]}`
	const v11 = `{"object":"list","platform":"api_server","data":[{"name":"terminal","configured":true,"enabled":false,"tools":["terminal"]}]}`
	const catalog = `{"providers":[{"slug":"deepseek","models":["deepseek-flash"]}]}`
	const listed = `{"models":[{"id":"deepseek-flash","provider":"deepseek"}]}`
	env := func(k string) string {
		return map[string]string{"MIRROR_MODE": "hermes", "HERMES_PROVIDER": "deepseek", "HERMES_API_KEY": "fixture"}[k]
	}
	for _, tc := range []struct {
		tools, models string
		status        int
		ok            bool
	}{
		{none, listed, 200, true},
		{v11, catalog, 200, true},
		{strings.Replace(v11, "api_server", "cli", 1), catalog, 200, false},
		{strings.Replace(v11, "false", "true", 1), catalog, 200, false},
		{`{"object":"list","data":[]}`, catalog, 200, false},
		{`{"platform":"api_server","data":[]}`, catalog, 200, false},
		{`{"object":"list","platform":"api_server","data":[{"enabled":true}]}`, catalog, 200, false},
		{`{"object":"list","platform":"api_server","data":[{"name":"clock","disabled":true}]}`, catalog, 200, false},
		{v11, `{"providers":[{"slug":"other","id":"deepseek","models":["deepseek-flash"]}]}`, 200, false},
		{v11, `{"providers":[{"slug":"other","models":["deepseek-flash"]}]}`, 200, false},
		{`{"toolsets":[],"count":0}`, listed, 200, true},
		{`{"toolsets":[],"count":1}`, listed, 200, false},
		{`{"toolsets":[],"count":-1}`, listed, 200, false},
		{`{"toolsets":{"clock":false},"count":1.5}`, listed, 200, false},
		{none, `{"providers":[{"id":"other","models":["deepseek-flash"]}]}`, 200, false},
		{none, `{"providers":[{"id":"deepseek","models":["deepseek-flash"]}]}`, 200, true},
		{none, `{"groups":[{"id":"deepseek-flash","models":[]}]}`, 200, false},
		{`{"toolsets":{"clock":false}}`, listed, 200, true},
		{`{}`, listed, 200, false},
		{`{"toolsets":[{"enabled":true}]}`, listed, 200, false},
		{`{"toolsets":[{"name":"clock","enabled":false},null]}`, listed, 200, false},
		{`{"toolsets":[{"name":"clock","enabled":false,"active":true}]}`, listed, 200, false},
		{`{"toolsets":[{"name":"clock","disabled":"yes"}]}`, listed, 200, false},
		{`{"toolsets":[],"enabled":["clock"]}`, listed, 200, false},
		{`{"error":false}`, listed, 200, false},
		{none, listed, 503, false},
		{none, `{"models":[],"description":"deepseek-flash"}`, 200, false},
		{none, `{"models":[{"id":"deepseek-flash","provider":"other"}]}`, 200, false},
	} {
		c := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/v1/toolsets" {
				return response(200, tc.tools)
			}
			if r.URL.Path != "/api/model/options" || r.URL.Query().Get("include_unconfigured") != "false" {
				t.Fatal("expected configured provider catalog")
			}
			return response(tc.status, tc.models)
		})}
		var out bytes.Buffer
		err := runPreflight(env, c, &out)
		if (err == nil) != tc.ok || strings.Contains(out.String(), "check: ok") != tc.ok {
			t.Errorf("%+v: err=%v output=%s", tc, err, out.String())
		}
	}
}
