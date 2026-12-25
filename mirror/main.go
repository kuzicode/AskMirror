package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

//go:embed web
var assets embed.FS

const (
	address            = "127.0.0.1:8787"
	defaultDeepSeekURL = "https://api.deepseek.com/chat/completions"
	defaultSpeechURL   = "https://api.openai.com/v1/audio/transcriptions"
	defaultDirectModel = "deepseek-flash"
	defaultHermesModel = "gpt-6.3-astra"
	defaultHermesProv  = "openai-codex"
	defaultSpeechModel = "gpt-transcribe"
)

type mirror struct {
	display   *displaySession
	upstream  *gateway
	dashboard *dashboardService
	officeJob officeJob
	busy      chan struct{}
	timeout   time.Duration
}

type modeInfo struct {
	Demo   bool   `json:"demo"`
	Voice  bool   `json:"voice"`
	Mode   string `json:"mode"`
	Label  string `json:"label"`
	Office bool   `json:"office,omitempty"`
}

func main() {
	if len(os.Args) > 1 {
		if len(os.Args) == 2 && os.Args[1] == "--check" {
			if err := runPreflight(os.Getenv, nil, os.Stdout); err != nil {
				log.Fatal(err)
			}
			return
		}
		log.Fatalf("unsupported arguments (only --check is supported)")
	}
	g, err := configure(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	if err := ensureHermesSafe(g, os.Getenv, os.Stderr); err != nil {
		log.Fatal(err)
	}
	dash, err := configureDashboard(os.Getenv, g == nil)
	if err != nil {
		log.Fatal(err)
	}
	site := &mirror{upstream: g, dashboard: dash, busy: make(chan struct{}, 1), timeout: 45 * time.Second}
	if id := os.Getenv("MIRROR_DISPLAY_ID"); len(id) == 64 && g != nil {
		site.display = &displaySession{id: id}
	}
	if g != nil && g.office && site.display == nil {
		log.Fatal("office mode requires an isolated kiosk display")
	}
	srv := &http.Server{
		Addr: address, Handler: site.routes(), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second,
	}
	mode := "demo"
	if g != nil {
		mode = g.mode
	}
	log.Printf("AskMirror http://%s (mode=%s)", address, mode)
	log.Fatal(srv.ListenAndServe())
}

func envOr(env func(string) string, name, fallback string) string {
	if v := strings.TrimSpace(env(name)); v != "" {
		return v
	}
	return fallback
}

func parseUpstreamURL(raw string) (string, bool, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil {
		return "", false, errors.New("invalid upstream URL")
	}
	host := strings.ToLower(u.Hostname())
	loopback := host == "127.0.0.1" || host == "localhost" || host == "::1"
	switch u.Scheme {
	case "https":
		return u.String(), loopback, nil
	case "http":
		if loopback {
			return u.String(), true, nil
		}
		return "", false, errors.New("remote upstream URL must use https")
	default:
		return "", false, errors.New("unsupported upstream URL scheme")
	}
}

func configureSpeech(env func(string) string, g *gateway) error {
	rawURL := strings.TrimSpace(env("MIRROR_TRANSCRIBE_URL"))
	speechKey := strings.TrimSpace(env("MIRROR_TRANSCRIBE_KEY"))
	if rawURL == "" && speechKey == "" {
		return nil
	}
	if rawURL == "" {
		rawURL = defaultSpeechURL
	}
	speechURL, loopback, err := parseUpstreamURL(rawURL)
	if err != nil {
		return fmt.Errorf("invalid MIRROR_TRANSCRIBE_URL: %w", err)
	}
	if !loopback && speechKey == "" {
		return errors.New("remote MIRROR_TRANSCRIBE_URL requires MIRROR_TRANSCRIBE_KEY")
	}
	g.speechURL = speechURL
	g.speechKey = speechKey
	g.speechModel = envOr(env, "MIRROR_TRANSCRIBE_MODEL", defaultSpeechModel)
	g.speechLang = strings.TrimSpace(env("MIRROR_TRANSCRIBE_LANG"))
	g.voiceEnabled = true
	return nil
}

func configure(env func(string) string) (*gateway, error) {
	mode := strings.ToLower(strings.TrimSpace(env("MIRROR_MODE")))
	if mode == "" || mode == "demo" {
		return nil, nil
	}
	g := &gateway{
		client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
	switch mode {
	case "direct", "deepseek":
		if err := configureDirect(env, g); err != nil {
			return nil, err
		}
	case "hermes":
		if err := configureHermes(env, g); err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("MIRROR_MODE must be demo, direct, deepseek, or hermes")
	}
	if err := configureSpeech(env, g); err != nil {
		return nil, err
	}
	return g, nil
}

func configureDirect(env func(string) string, g *gateway) error {
	chatURL, loopback, err := parseUpstreamURL(envOr(env, "MIRROR_API_URL", defaultDeepSeekURL))
	if err != nil {
		return fmt.Errorf("invalid MIRROR_API_URL: %w", err)
	}
	key := strings.TrimSpace(env("MIRROR_API_KEY"))
	if key == "" {
		key = strings.TrimSpace(env("DEEPSEEK_API_KEY"))
	}
	if key == "" && !loopback {
		return errors.New("direct mode requires MIRROR_API_KEY or DEEPSEEK_API_KEY")
	}
	g.mode = "direct"
	g.chatURL = chatURL
	g.key = key
	g.model = envOr(env, "MIRROR_MODEL", defaultDirectModel)
	g.visionModel = strings.TrimSpace(env("MIRROR_VISION_MODEL"))
	if hostnameOnly(chatURL) == "api.deepseek.com" {
		g.label = "DeepSeek 模式"
	} else {
		g.label = "直连模式"
	}
	return nil
}

func configureHermes(env func(string) string, g *gateway) error {
	port, err := strconv.Atoi(envOr(env, "HERMES_PORT", "8642"))
	if err != nil || port < 1 || port > 65535 {
		return errors.New("invalid HERMES_PORT")
	}
	key := strings.TrimSpace(env("HERMES_API_KEY"))
	if key == "" {
		return errors.New("hermes mode requires HERMES_API_KEY")
	}
	rawProv := strings.TrimSpace(env("HERMES_PROVIDER"))
	prov := defaultHermesProv
	if rawProv != "" {
		if strings.EqualFold(rawProv, "default") || strings.EqualFold(rawProv, "auto") {
			prov = ""
		} else {
			prov = rawProv
		}
	}
	modelFallback := defaultHermesModel
	switch strings.ToLower(prov) {
	case "deepseek":
		modelFallback = defaultDirectModel
	case "":
		modelFallback = "hermes-agent"
	}
	switch env("HERMES_OFFICE") {
	case "1":
		g.office = true
	case "", "0":
	default:
		return errors.New("HERMES_OFFICE must be 0 or 1")
	}
	g.mode = "hermes"
	g.chatURL = fmt.Sprintf("http://127.0.0.1:%d/v1/chat/completions", port)
	g.key = key
	g.provider = prov
	g.model = envOr(env, "HERMES_MODEL", modelFallback)
	g.visionModel = strings.TrimSpace(env("MIRROR_VISION_MODEL"))
	g.label = hermesLabel(prov, g.model)
	return nil
}

func hermesLabel(provider, model string) string {
	switch strings.ToLower(provider) {
	case defaultHermesProv:
		return "Hermes · 订阅"
	case "deepseek":
		return "Hermes · DeepSeek"
	default:
		if strings.HasPrefix(strings.ToLower(model), "deepseek") {
			return "Hermes · DeepSeek"
		}
		return "Hermes 模式"
	}
}

func (m *mirror) modeSnapshot() modeInfo {
	if m.upstream == nil {
		return modeInfo{Demo: true, Voice: true, Mode: "demo", Label: "本机演示"}
	}
	return modeInfo{Demo: false, Voice: m.upstream.voiceEnabled, Mode: m.upstream.mode, Label: m.upstream.label, Office: m.upstream.office}
}

func (m *mirror) routes() http.Handler {
	public, err := fs.Sub(assets, "web")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(public))
	mux.HandleFunc("GET /api/mode", func(w http.ResponseWriter, r *http.Request) {
		send(w, 200, m.modeSnapshot())
	})
	mux.HandleFunc("GET /api/dashboard", m.dashboardHandler)
	ask, dialogue := m.protect(m.ask), m.protect(m.dialogue)
	transcribe := m.protect(m.transcribe)
	if m.upstream != nil && m.upstream.office {
		// The display guard verifies origin + header + per-launch capability.
		// Office turns reserve the main session after local commands.
		ask = m.display.only(m.ask)
		dialogue = m.dialogue
		transcribe = m.display.only(transcribe)
	}
	mux.HandleFunc("POST /api/ask", ask)
	mux.HandleFunc("POST /api/transcribe", transcribe)
	if m.display != nil {
		mux.HandleFunc("POST /api/listen", m.display.only(m.listen))
		mux.HandleFunc("POST /api/dialogue", m.display.only(dialogue))
	} else {
		mux.HandleFunc("POST /api/listen", http.NotFound)
		mux.HandleFunc("POST /api/dialogue", http.NotFound)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'; object-src 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(self), microphone=(self), geolocation=()")
		if r.Host != address && r.Host != "localhost:8787" {
			http.Error(w, "invalid host", 403)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func send(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Print("response write failed")
	}
}

func fail(w http.ResponseWriter, status int, message string) {
	send(w, status, map[string]string{"error": message})
}

func (m *mirror) protect(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("X-AskMirror") != "1" {
			fail(w, 403, "仅接受本机镜面请求")
			return
		}
		select {
		case m.busy <- struct{}{}:
			defer func() { <-m.busy }()
		default:
			fail(w, 429, "上一轮还在处理，请稍后再试")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), m.timeout)
		defer cancel()
		next(w, r.WithContext(ctx))
	}
}

func readBody(w http.ResponseWriter, r *http.Request, limit int64) []byte {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil || len(data) == 0 {
		fail(w, 400, "请求为空、过大或读取失败")
		return nil
	}
	return data
}

func (m *mirror) dashboardHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dashboardHandlerTimeout)
	defer cancel()
	send(w, 200, m.dashboard.snapshot(ctx))
}

func (m *mirror) ask(w http.ResponseWriter, r *http.Request) {
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "application/json" {
		fail(w, 415, "请使用 JSON")
		return
	}
	body := readBody(w, r, 1<<20)
	if body == nil {
		return
	}
	q, err := parseQuestion(body, m.upstream == nil)
	if err != nil {
		fail(w, 400, "请输入 1 至 500 字，照片需为单张 JPEG")
		return
	}
	if m.upstream == nil {
		send(w, 200, map[string]string{"text": demoAnswer(q)})
		return
	}
	if q.Image == "" {
		if reply := m.localAnswer(r.Context(), q.Text, nil); reply != "" {
			result(w, "ask", reply, nil)
			return
		}
	}
	ctx := r.Context()
	if m.upstream.office {
		job, done := m.officeJob.begin(ctx, false)
		if job == nil {
			fail(w, 429, officeBusy)
			return
		}
		defer done()
		ctx = job
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(officeTimeout + time.Second))
	}
	text, err := m.upstream.answer(ctx, q)
	result(w, "ask", text, err)
}

func (m *mirror) transcribe(w http.ResponseWriter, r *http.Request) {
	if m.upstream == nil || !m.upstream.voiceEnabled {
		fail(w, 503, "语音转写未启用，请打字")
		return
	}
	filename, ok := audioFilename(r.Header.Get("Content-Type"))
	if !ok {
		fail(w, 415, "仅支持 WAV 或 WebM 录音")
		return
	}
	data := readBody(w, r, 2<<20)
	if data == nil {
		return
	}
	if filename == "voice.wav" && !validWAVHeader(data) {
		fail(w, 400, "无效的 WAV 录音数据")
		return
	}
	text, err := m.upstream.transcribe(r.Context(), data, filename)
	result(w, "transcribe", text, err)
}

func errorSummary(err error) string {
	var status upstreamStatusError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.As(err, &status):
		return fmt.Sprintf("http_%d", status.code)
	case errors.Is(err, errUpstreamTooLarge):
		return "response_too_large"
	case errors.Is(err, errUpstreamDecode):
		return "invalid_json"
	case errors.Is(err, errUpstreamEmpty):
		return "empty_choices"
	default:
		return "transport_error"
	}
}

func result(w http.ResponseWriter, op, text string, err error) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		log.Printf("mirror %s failed: %s", op, errorSummary(err))
		fail(w, 504, "等待超时，请稍后再试")
	case err != nil:
		log.Printf("mirror %s failed: %s", op, errorSummary(err))
		fail(w, 502, "上游服务不可用，请检查连接、授权和模型配置")
	case strings.TrimSpace(text) == "" || utf8.RuneCountInString(text) > 8000:
		log.Printf("mirror %s failed: invalid_text", op)
		fail(w, 502, "未收到有效内容，请重试")
	default:
		out := strings.TrimSpace(text)
		if op == "ask" {
			out = cleanReply(out)
		}
		if out == "" {
			log.Printf("mirror %s failed: invalid_text", op)
			fail(w, 502, "未收到有效内容，请重试")
			return
		}
		send(w, 200, map[string]string{"text": out})
	}
}
