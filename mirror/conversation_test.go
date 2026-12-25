package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestDisplayIsolation(t *testing.T) {
	m := testMirror(t, func(r *http.Request) (*http.Response, error) { t.Fatal("unexpected model call"); return nil, nil })
	for _, path := range []string{"/api/listen", "/api/dialogue"} {
		m.display = nil
		check(t, m, postRequest(path, "application/json", "{}"), 404)
		m.display = &displaySession{id: strings.Repeat("b", 64)}
		for _, id := range []string{"", strings.Repeat("a", 64), m.display.id} {
			r := postRequest(path, "application/json", "{}")
			r.Header.Set("X-AskMirror-Display", id)
			if id == m.display.id {
				r.Header.Set("Origin", "https://example.org")
			}
			check(t, m, r, 403)
		}
	}
	m.display.listening.Store(true)
	r := postRequest("/api/listen", "application/json", "")
	r.Header.Set("X-AskMirror-Display", m.display.id)
	check(t, m, r, 409)
	t.Setenv("HERMES_API_KEY", "private-detail")
	t.Setenv("MIRROR_DISPLAY_ID", "private-detail")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	cmd := speechWorker(r)
	if strings.Contains(strings.Join(append(cmd.Args, cmd.Env...), " "), "private-detail") {
		t.Fatal("credential leaked to worker")
	}
}

func TestVoiceStreamAndContext(t *testing.T) {
	m := testMirror(t, func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		var req struct {
			Stream   bool
			Messages []struct{ Role, Content string }
		}
		if json.Unmarshal(raw, &req) != nil || !req.Stream || len(req.Messages) != 4 || req.Messages[1].Role != "user" ||
			req.Messages[2].Role != "assistant" || req.Messages[3].Content != "还有呢" || r.Header.Get("X-AskMirror-Display") != "" ||
			r.Header.Get("X-Hermes-Session-Id") == "" {
			t.Fatalf("invalid request")
		}
		return response(200, `data: {"choices":[{"delta":{"reasoning_content":"private-reasoning"}}]}

data: {"choices":[{"delta":{"content":"月光"}}]}

data: {"choices":[{"delta":{"content":"如水。"},"finish_reason":"stop"}]}

data: [DONE]
`)
	})
	m.display = &displaySession{id: strings.Repeat("a", 64)}
	request := func(body string, status int) string {
		r := postRequest("/api/dialogue", "application/json", body)
		r.Header.Set("X-AskMirror-Display", m.display.id)
		return check(t, m, r, status)
	}
	got := request(`{"text":"还有呢","history":[{"question":"夜色怎样","answer":"星光点点。"}]}`, 200)
	if !strings.Contains(got, `"state":"partial","text":"月光"`) || !strings.Contains(got, `"state":"answer","text":"月光如水。"`) {
		t.Fatal(got)
	}
	for _, bad := range []string{`{"text":" "}`, `{"text":"x","history":[{"role":"system","content":"x"}]}`, `{"text":"x","image":"abc"}`, `{"text":"x","history":[{},{},{},{},{}]}`, `{"text":"x"}{}`} {
		request(bad, 400)
	}
}

func TestStreamRejectsIncompleteOrPrivateData(t *testing.T) {
	for _, sample := range []string{`data: {"choices":[{"delta":{"content":"字"}}]}`, `data: {"error":"private-detail"}`, `data: [DONE]`, "data: invalid"} {
		if err := readChat(strings.NewReader(sample), func(e voiceEvent) error {
			if e.State == "answer" || strings.Contains(e.Text, "private-detail") {
				t.Fatal("invalid answer")
			}
			return nil
		}); err == nil {
			t.Fatal("expected stream rejection")
		}
	}
}

func TestStreamWaitsForContentAfterSplitSalutation(t *testing.T) {
	for _, chunks := range [][]string{{"主", "人", "，"}, {"B", "os", "s", " "}, {"好的，主", "人，"}} {
		var stream strings.Builder
		for _, piece := range append(chunks, "请放心。") {
			stream.WriteString(`data: {"choices":[{"delta":{"content":"` + piece + `"}}]}` + "\n\n")
		}
		stream.WriteString("data: [DONE]\n\n")
		var states []string
		err := readChat(strings.NewReader(stream.String()), func(e voiceEvent) error {
			if e.Text != "请放心。" {
				t.Errorf("unexpected visible fragment: %q", e.Text)
			}
			states = append(states, e.State)
			return nil
		})
		if err != nil || strings.Join(states, ",") != "partial,answer" {
			t.Fatalf("states=%v err=%v", states, err)
		}
	}
}

func TestHermesResumesOnlyWithinWake(t *testing.T) {
	var ids []string
	m := testMirror(t, func(r *http.Request) (*http.Response, error) {
		ids = append(ids, r.Header.Get("X-Hermes-Session-Id"))
		return response(200, `data: {"choices":[{"delta":{"content":"好"},"finish_reason":"stop"}]}
data: [DONE]
`)
	})
	m.display = &displaySession{id: strings.Repeat("c", 64)}
	say := func() {
		r := postRequest("/api/dialogue", "application/json", `{"text":"同一个问题"}`)
		r.Header.Set("X-AskMirror-Display", m.display.id)
		check(t, m, r, 200)
	}
	m.display.transition("wake")
	say()
	m.display.transition("speech")
	m.display.transition("question")
	say()
	m.display.transition("wake")
	say()
	m.display.transition("exit")
	if m.display.voiceID.Load() != nil {
		t.Fatal("exit retained voice session")
	}
	m.display.transition("wake")
	say()
	if len(ids) != 4 || ids[0] == "" || ids[0] != ids[1] || ids[1] != ids[2] || ids[2] == ids[3] {
		t.Fatal("Hermes conversation isolation failed")
	}
}

func TestOnlyLocalWordsForToolProgress(t *testing.T) {
	body := "event: hermes.tool.progress\ndata: {\"tool\":\"web_search\",\"status\":\"running\",\"preview\":\"hidden\"}\n\nevent: hermes.tool.progress\ndata: {\"status\":\"completed\"}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"好了\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n"
	var events []voiceEvent
	err := readChat(strings.NewReader(body), func(e voiceEvent) error {
		events = append(events, e)
		return nil
	})
	if err != nil || len(events) != 3 || events[0] != (voiceEvent{State: "working", Text: "我去查一查"}) || events[2].Text != "好了" {
		t.Fatal(err, events)
	}
}

func TestStreamReasoningAndCompletedToolStepsAreSanitized(t *testing.T) {
	body := strings.Join([]string{
		`data: {"choices":[{"delta":{"reasoning_content":"secret-chain-of-thought"}}]}`,
		"event: hermes.tool.progress\n" + `data: {"tool":"terminal","status":"running","command":"secret-cmd"}`,
		"event: hermes.tool.progress\n" + `data: {"tool":"terminal","status":"completed","output":"secret-out"}`,
		`data: {"choices":[{"delta":{"content":"杭州今天多云。"},"finish_reason":"stop"}]}`,
		`data: [DONE]`,
	}, "\n\n") + "\n"
	var events []voiceEvent
	err := readChat(strings.NewReader(body), func(e voiceEvent) error {
		for _, secret := range []string{"secret-chain", "secret-cmd", "secret-out"} {
			if strings.Contains(e.Text, secret) {
				t.Fatalf("leaked internal detail: %+v", e)
			}
		}
		events = append(events, e)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 5 || events[0].State != "step" || events[1] != (voiceEvent{State: "working", Text: "我在本地查一下"}) ||
		events[2].State != "step_done" || events[3].State != "partial" || events[4].Text != "杭州今天多云。" {
		t.Fatalf("unexpected events: %+v", events)
	}
}
