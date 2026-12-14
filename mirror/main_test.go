package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type transport func(*http.Request) (*http.Response, error)

func (fn transport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func response(status int, body string) (*http.Response, error) {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
}

func testMirrorWithEnv(t *testing.T, values map[string]string, round transport) *mirror {
	t.Helper()
	m := &mirror{busy: make(chan struct{}, 1), timeout: time.Second}
	if values != nil {
		g, err := configure(func(k string) string { return values[k] })
		if err != nil {
			t.Fatal(err)
		}
		if g != nil && round != nil {
			g.client.Transport = round
		}
		m.upstream = g
	}
	return m
}

func testMirror(t *testing.T, round transport) *mirror {
	t.Helper()
	if round == nil {
		return testMirrorWithEnv(t, nil, nil)
	}
	return testMirrorWithEnv(t, map[string]string{
		"MIRROR_MODE": "hermes", "HERMES_API_KEY": "gateway-test", "MIRROR_TRANSCRIBE_KEY": "speech-test",
	}, round)
}

func samplePhoto(t *testing.T) string {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 4, 3)), nil); err != nil {
		t.Fatal(err)
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func postRequest(path, kind, body string) *http.Request {
	r := httptest.NewRequest("POST", "http://"+address+path, strings.NewReader(body))
	r.Header.Set("Origin", "http://"+address)
	r.Header.Set("X-AskMirror", "1")
	r.Header.Set("Content-Type", kind)
	return r
}

func ask(text string) *http.Request {
	return postRequest("/api/ask", "application/json", text)
}

func check(t *testing.T, m *mirror, r *http.Request, status int) string {
	t.Helper()
	w := httptest.NewRecorder()
	m.routes().ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s got %d, want %d: %.200s", r.URL.Path, w.Code, status, w.Body.String())
	}
	for _, secret := range []string{"gateway-test", "speech-test", "deepseek-test", "private-detail", "private-reasoning"} {
		if strings.Contains(w.Body.String(), secret) {
			t.Fatal("private response data disclosed")
		}
	}
	return w.Body.String()
}

func TestConfig(t *testing.T) {
	bad := []map[string]string{
		{"MIRROR_MODE": "bad"},
		{"MIRROR_MODE": "hermes"},
		{"MIRROR_MODE": "hermes", "HERMES_API_KEY": "key", "HERMES_PORT": "0"},
		{"MIRROR_MODE": "direct"},
		{"MIRROR_MODE": "direct", "MIRROR_API_URL": "http://example.com/v1/chat/completions", "MIRROR_API_KEY": "key"},
		{"MIRROR_MODE": "direct", "MIRROR_API_URL": "https://user:pass@api.deepseek.com/chat/completions", "MIRROR_API_KEY": "key"},
		{"MIRROR_MODE": "direct", "DEEPSEEK_API_KEY": "key", "MIRROR_TRANSCRIBE_URL": "http://example.com/v1/audio/transcriptions", "MIRROR_TRANSCRIBE_KEY": "k"},
		{"MIRROR_MODE": "direct", "DEEPSEEK_API_KEY": "key", "MIRROR_TRANSCRIBE_URL": "https://api.example.com/v1/audio/transcriptions"},
	}
	for _, values := range bad {
		if _, err := configure(func(k string) string { return values[k] }); err == nil {
			t.Fatalf("accepted invalid settings: %v", values)
		}
	}
	if g, err := configure(func(k string) string {
		if k == "MIRROR_MODE" {
			return ""
		}
		return "ignored"
	}); err != nil || g != nil {
		t.Fatal("demo must be explicit opt-out of networking by default")
	}
	local, err := configure(func(k string) string {
		return map[string]string{
			"MIRROR_MODE":           "direct",
			"MIRROR_API_URL":        "http://127.0.0.1:11434/v1/chat/completions",
			"MIRROR_TRANSCRIBE_URL": "http://127.0.0.1:8000/v1/audio/transcriptions",
		}[k]
	})
	if err != nil || !local.voiceEnabled || local.label != "直连模式" {
		t.Fatalf("expected loopback direct+stt without keys, got err=%v g=%+v", err, local)
	}
}

func TestPublicFiles(t *testing.T) {
	m := testMirror(t, func(r *http.Request) (*http.Response, error) { t.Fatal("unexpected network"); return nil, nil })
	for path, status := range map[string]int{"/": 200, "/app.mjs": 200, "/api/mode": 200, "/config": 404, "/config/config.js": 404, "/.env": 404, "/main.go": 404, "/v1/chat/completions": 404} {
		check(t, m, httptest.NewRequest("GET", "http://"+address+path, nil), status)
	}
	out := check(t, m, httptest.NewRequest("GET", "http://"+address+"/api/mode", nil), 200)
	var got modeInfo
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.Demo || !got.Voice || got.Mode != "hermes" || got.Label != "Hermes · 订阅" {
		t.Fatalf("unexpected mode snapshot: %s", out)
	}
}

func TestDemo(t *testing.T) {
	m := testMirror(t, nil)
	for body, word := range map[string]string{`{"text":"你好"}`: "魔镜在听", `{"text":"看","image":"demo"}`: "模拟照片"} {
		if got := check(t, m, ask(body), 200); !strings.Contains(got, word) {
			t.Fatal(got)
		}
	}
	check(t, m, postRequest("/api/transcribe", "audio/webm", "test"), 503)
}

func TestRequestBoundaries(t *testing.T) {
	m := testMirror(t, func(r *http.Request) (*http.Response, error) {
		t.Fatal("untrusted request reached gateway")
		return nil, nil
	})
	const ok = `{"text":"ok"}`
	for _, raw := range []string{"", `{"text":" "}`, ok + ok, `{"text":"ok","model":"override"}`, `{"text":"ok","image":"https://example.com"}`,
		`{"text":"ok","image":"demo"}`, `{"text":"ok","image":"data:image/jpeg;base64,aGVsbG8="}`, `{"text":"` + strings.Repeat("问", 501) + `"}`, strings.Repeat("a", 1<<20+1)} {
		check(t, m, ask(raw), 400)
	}
	for _, name := range []string{"Origin", "X-AskMirror"} {
		r := ask(ok)
		r.Header.Set(name, "https://example.com")
		check(t, m, r, 403)
	}
	spoof := ask(ok)
	spoof.Host = "example.com"
	spoof.Header.Set("Origin", "http://example.com")
	check(t, m, spoof, 403)
	check(t, m, postRequest("/api/ask", "text/plain", ok), 415)
	check(t, m, postRequest("/api/transcribe", "audio/mp3", "test"), 415)
	check(t, m, postRequest("/api/transcribe", "audio/webm", strings.Repeat("a", 2<<20+1)), 400)
	m.busy <- struct{}{}
	check(t, m, ask(ok), 429)
}

func TestDirectDeepSeekAndVisionRouting(t *testing.T) {
	photo := samplePhoto(t)
	var models []string
	m := testMirrorWithEnv(t, map[string]string{
		"MIRROR_MODE":         "deepseek",
		"DEEPSEEK_API_KEY":    "deepseek-test",
		"MIRROR_MODEL":        "deepseek-v4-pro",
		"MIRROR_VISION_MODEL": "deepseek-flash",
	}, func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != defaultDeepSeekURL || r.Header.Get("Authorization") != "Bearer deepseek-test" {
			t.Fatalf("unexpected direct route or auth: %s", r.URL.String())
		}
		if r.Header.Get("X-Hermes-Session-Id") != "" {
			t.Fatal("direct mode must not send Hermes session header")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if _, hasProvider := body["provider"]; hasProvider {
			t.Fatal("direct mode must not send Hermes provider field")
		}
		models = append(models, body["model"].(string))
		return response(200, `{"choices":[{"message":{"content":"收到","reasoning_content":"private-reasoning"}}]}`)
	})
	out := check(t, m, httptest.NewRequest("GET", "http://"+address+"/api/mode", nil), 200)
	if !strings.Contains(out, `"label":"DeepSeek 模式"`) || !strings.Contains(out, `"voice":false`) {
		t.Fatalf("unexpected deepseek mode: %s", out)
	}
	check(t, m, ask(`{"text":"今天穿什么"}`), 200)
	check(t, m, ask(`{"text":"看看这个","image":"`+photo+`"}`), 200)
	if len(models) != 2 || models[0] != "deepseek-v4-pro" || models[1] != "deepseek-flash" {
		t.Fatalf("unexpected model routing: %v", models)
	}
	check(t, m, postRequest("/api/transcribe", "audio/webm", "synthetic"), 503)
}

func TestHermesRouteAndPhoto(t *testing.T) {
	photo := samplePhoto(t)
	sessions := map[string]bool{}
	m := testMirror(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "http://127.0.0.1:8642/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer gateway-test" {
			t.Fatal("wrong endpoint or credentials")
		}
		id := r.Header.Get("X-Hermes-Session-Id")
		if id == "" || sessions[id] {
			t.Fatal("reused session")
		}
		sessions[id] = true
		var query struct {
			Model, Provider string
			Messages        []struct {
				Role    string
				Content json.RawMessage
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&query); err != nil {
			t.Fatal(err)
		}
		if query.Model != defaultHermesModel || query.Provider != defaultHermesProv || len(query.Messages) != 2 || query.Messages[1].Role != "user" {
			t.Fatal("unexpected Hermes request")
		}
		var parts []struct {
			Type, Text string
			Image      struct{ URL string } `json:"image_url"`
		}
		if err := json.Unmarshal(query.Messages[1].Content, &parts); err != nil {
			t.Fatal(err)
		}
		if len(parts) != 2 || parts[0].Text != "看" || parts[0].Type != "text" || parts[1].Type != "image_url" || parts[1].Image.URL != photo {
			t.Fatal("image mismatch")
		}
		return response(200, `{"choices":[{"message":{"content":"回答","reasoning_content":"private-reasoning"}}]}`)
	})
	for range 2 {
		got := check(t, m, ask(`{"text":"看","image":"`+photo+`"}`), 200)
		if got != "{\"text\":\"回答\"}\n" {
			t.Fatal(got)
		}
	}
	if len(sessions) != 2 {
		t.Fatal("expected two independent turns")
	}
}

func TestTranscription(t *testing.T) {
	m := testMirrorWithEnv(t, map[string]string{
		"MIRROR_MODE":             "direct",
		"DEEPSEEK_API_KEY":        "deepseek-test",
		"MIRROR_TRANSCRIBE_URL":   "http://127.0.0.1:8000/v1/audio/transcriptions",
		"MIRROR_TRANSCRIBE_MODEL": "whisper-small",
	}, func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "http://127.0.0.1:8000/v1/audio/transcriptions" || r.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected loopback transcription route or auth: %s %q", r.URL.String(), r.Header.Get("Authorization"))
		}
		if err := r.ParseMultipartForm(4096); err != nil {
			t.Fatal(err)
		}
		file, h, err := r.FormFile("file")
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		data, err := io.ReadAll(file)
		if err != nil || string(data) != "synthetic" || h.Filename != "voice.webm" || r.FormValue("model") != "whisper-small" {
			t.Fatal("wrong form")
		}
		return response(200, `{"text":"你好"}`)
	})
	req := func() *http.Request { return postRequest("/api/transcribe", "audio/webm;codecs=opus", "synthetic") }
	if got := check(t, m, req(), 200); got != "{\"text\":\"你好\"}\n" {
		t.Fatal(got)
	}
	m.upstream.voiceEnabled = false
	check(t, m, req(), 503)
}

func TestUpstreamFailuresAndSanitizedLogs(t *testing.T) {
	var logs bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(prev) })

	const input = `{"text":"你好"}`
	for _, body := range []string{`{"choices":[]}`, `{"choices":[{"message":{"content":" "}}]}`, "bad", strings.Repeat("a", 256<<10+1)} {
		m := testMirror(t, func(*http.Request) (*http.Response, error) { return response(200, body) })
		check(t, m, ask(input), 502)
	}
	m := testMirror(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "127.0.0.1:8642" {
			t.Fatal("followed redirect")
		}
		resp, _ := response(307, "private-detail")
		resp.Header.Set("Location", "https://example.com")
		return resp, nil
	})
	check(t, m, ask(input), 502)
	m.upstream.client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, context.DeadlineExceeded
	})
	m.timeout = time.Millisecond
	check(t, m, ask(input), 504)
	m.upstream.client.Transport = transport(func(*http.Request) (*http.Response, error) { return response(401, "private-detail") })
	check(t, m, ask(input), 502)

	logged := logs.String()
	for _, want := range []string{"http_401", "http_307", "timeout", "response_too_large", "invalid_json", "empty_choices"} {
		if !strings.Contains(logged, want) {
			t.Fatalf("missing sanitized log marker %q in:\n%s", want, logged)
		}
	}
	for _, secret := range []string{"gateway-test", "speech-test", "private-detail", "你好"} {
		if strings.Contains(logged, secret) {
			t.Fatalf("sensitive string %q leaked to logs:\n%s", secret, logged)
		}
	}
}
