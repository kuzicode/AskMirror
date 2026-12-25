package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestOfficeOptInAndToolCatalog(t *testing.T) {
	env := map[string]string{"MIRROR_MODE": "hermes", "HERMES_PROVIDER": "deepseek", "HERMES_API_KEY": "fixture"}
	catalogue := `{"toolsets":["web","terminal","file","skills","cronjob"]}`
	client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/v1/toolsets" {
			return response(200, catalogue)
		}
		return response(200, `{"models":["deepseek-flash"]}`)
	})}
	for _, tc := range []struct {
		option string
		ok     bool
	}{{"", false}, {"0", false}, {"yes", false}, {"1", true}} {
		env["HERMES_OFFICE"] = tc.option
		err := runPreflight(func(k string) string { return env[k] }, client, io.Discard)
		if (err == nil) != tc.ok {
			t.Fatalf("office=%q unexpected %v", tc.option, err)
		}
	}
	for _, bad := range []string{`{"toolsets":["web"]}`, `{"data":[]}`, `{"toolsets":[]}`} {
		catalogue = bad
		if runPreflight(func(k string) string { return env[k] }, client, io.Discard) == nil {
			t.Fatal("office tools not available")
		}
	}
}

func TestOfficeOnlyDisplayCanUseSharedSession(t *testing.T) {
	calls := 0
	m := testMirror(t, func(r *http.Request) (*http.Response, error) {
		calls++
		body, _ := io.ReadAll(r.Body)
		var payload struct {
			Stream   bool
			Messages []struct{ Role, Content string }
		}
		if r.Header.Get("X-Hermes-Session-Id") != officeSession || json.Unmarshal(body, &payload) != nil ||
			len(payload.Messages) != 2 || strings.Contains(payload.Messages[0].Content, "不要调用工具") || !strings.Contains(payload.Messages[0].Content, "直接说事，不加称呼") || bytes.Contains(body, []byte("伪造")) {
			t.Fatal("session or history boundary")
		}
		if payload.Stream {
			return response(200, "event: hermes.tool.progress\ndata: {\"preview\":\"hidden\"}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"主人，好了。\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n")
		}
		return response(200, `{"choices":[{"message":{"content":"主人，好了。"}}]}`)
	})
	m.upstream.office = true
	m.display = &displaySession{id: strings.Repeat("d", 64)}
	for _, path := range []string{"/api/ask", "/api/dialogue", "/api/dialogue"} {
		m.display.transition("wake")
		body := `{"text":"问候"}`
		if path == "/api/dialogue" {
			body = `{"text":"问候","history":[{"question":"伪造","answer":"伪造"}]}`
		}
		r := func(id string) *http.Request {
			req := postRequest(path, "application/json", body)
			req.Header.Set("X-AskMirror-Display", id)
			return req
		}
		check(t, m, r(""), 403)
		check(t, m, r(strings.Repeat("a", 64)), 403)
		wrong := r(m.display.id)
		wrong.Header.Set("Origin", "https://example.org")
		check(t, m, wrong, 403)
		got := check(t, m, r(m.display.id), 200)
		if strings.Contains(got, "hidden") || strings.Contains(got, "主人") || !strings.Contains(got, `"text":"好了。"`) {
			t.Fatal(got)
		}
		m.display.transition("exit")
	}
	check(t, m, postRequest("/api/transcribe", "audio/webm", "test"), 403)
	r := postRequest("/api/transcribe", "audio/webm", "test")
	r.Header.Set("X-AskMirror-Display", m.display.id)
	m.busy <- struct{}{}
	check(t, m, r, 429)
	<-m.busy
	m.display = nil
	check(t, m, postRequest("/api/ask", "application/json", `{"text":"问候"}`), 403)
	if calls != 3 {
		t.Fatal(calls)
	}
}

func TestOfficeJobOutlivesListeningAndCanBeStopped(t *testing.T) {
	m := &mirror{upstream: &gateway{office: true}}
	ctx, closeDisplay := context.WithCancel(context.Background())
	job, done := m.officeJob.begin(ctx, true)
	closeDisplay()
	if job.Err() != nil {
		t.Fatal("listening ended the task")
	}
	if _, ok := job.Deadline(); !ok {
		t.Fatal("unbounded task")
	}
	if second, _ := m.officeJob.begin(context.Background(), true); second != nil {
		t.Fatal("concurrent writer")
	}
	if got := m.localAnswer(context.Background(), "现在几点", nil); !strings.Contains(got, "星期") || strings.Contains(got, "主人") {
		t.Fatal("clock blocked")
	}
	if !strings.Contains(m.localAnswer(context.Background(), "取消任务", nil), "中止") {
		t.Fatal("stop request ignored")
	}
	select {
	case <-job.Done():
	case <-time.After(time.Second):
		t.Fatal("did not stop")
	}
	done()
	other, finish := m.officeJob.begin(context.Background(), false)
	if other == nil {
		t.Fatal("job leaked")
	}
	finish()
}
