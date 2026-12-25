package main

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// The kiosk has a fresh per-launch handoff. A normal browser or tunnel has no
// access to microphone events, even when it requests the fullscreen layout.
type displaySession struct {
	id        string
	listening atomic.Bool
	voiceID   atomic.Pointer[string]
}

// In restricted mode, Hermes 1.1.0 replaces body history with the transcript selected by its
// session header. Share that ID only between wake and exit on this display.
func (d *displaySession) transition(event string) {
	switch event {
	case "wake":
		if d.voiceID.Load() == nil {
			id := "mirror-" + rand.Text()
			d.voiceID.Store(&id)
		}
	case "exit":
		d.voiceID.Store(nil)
	}
}

func (d *displaySession) only(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if d == nil || len(d.id) != 64 || r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("X-AskMirror") != "1" ||
			subtle.ConstantTimeCompare([]byte(d.id), []byte(r.Header.Get("X-AskMirror-Display"))) != 1 {
			fail(w, 403, "仅限本机显示窗口")
			return
		}
		next(w, r)
	}
}

type voiceEvent struct {
	State string `json:"state"`
	Text  string `json:"text,omitempty"`
}

func emitVoice(w http.ResponseWriter, e voiceEvent) error {
	w.Header().Set("Content-Type", "application/x-ndjson")
	if err := json.NewEncoder(w).Encode(e); err != nil {
		return err
	}
	return http.NewResponseController(w).Flush()
}

func speechWorker(r *http.Request) *exec.Cmd {
	root := filepath.Join(os.Getenv("HOME"), ".local/share/askmirror")
	args := []string{"-I", "-B", "voice.py", filepath.Join(root, "voice-models"), strconv.Itoa(os.Getpid())}
	if hw := strings.TrimSpace(os.Getenv("MIRROR_VOICE_HOTWORDS")); hw != "" {
		if info, err := os.Stat(hw); err == nil && info.Mode().IsRegular() {
			args = append(args, hw)
		}
	}
	cmd := exec.CommandContext(r.Context(), filepath.Join(root, "voice-env/bin/python"), args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "OPENBLAS_NUM_THREADS=1", "OMP_NUM_THREADS=1", "LANG=C.UTF-8",
		"HOME=" + os.Getenv("XDG_RUNTIME_DIR") + "/askmirror-kiosk", "XDG_RUNTIME_DIR=" + os.Getenv("XDG_RUNTIME_DIR")}
	return cmd
}

func (m *mirror) listen(w http.ResponseWriter, r *http.Request) {
	if !m.display.listening.CompareAndSwap(false, true) {
		fail(w, 409, "已有唤醒窗口")
		return
	}
	defer m.display.listening.Store(false)
	defer m.display.transition("exit")
	cmd := speechWorker(r)
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		fail(w, 503, "本地语音未就绪")
		return
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	ctrl := http.NewResponseController(w)
	lines := bufio.NewScanner(out)
	lines.Buffer(make([]byte, 4096), 8192)
	for lines.Scan() {
		var event voiceEvent
		if json.Unmarshal(lines.Bytes(), &event) != nil {
			break
		}
		switch event.State {
		case "beat", "ready", "wake", "speech", "exit":
			event.Text = ""
		case "hearing":
			event.Text = strings.TrimSpace(event.Text)
			if event.Text == "" || utf8.RuneCountInString(event.Text) > 120 {
				continue
			}
		case "question":
			if strings.TrimSpace(event.Text) == "" || utf8.RuneCountInString(event.Text) > 500 {
				return
			}
		default:
			return
		}
		m.display.transition(event.State)
		// The worker emits a heartbeat every 3s. Keep only this response open.
		if ctrl.SetWriteDeadline(time.Now().Add(10*time.Second)) != nil {
			return
		}
		if emitVoice(w, event) != nil {
			return
		}
	}
	if r.Context().Err() == nil {
		_ = emitVoice(w, voiceEvent{State: "offline"})
	}
}

type turn struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

type spokenQuery struct {
	Text    string `json:"text"`
	History []turn `json:"history"`
}

func parseSpoken(body []byte) (spokenQuery, error) {
	var q spokenQuery
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF || len(q.History) > 4 ||
		strings.TrimSpace(q.Text) == "" || utf8.RuneCountInString(q.Text) > 500 {
		return q, errUpstreamDecode
	}
	for _, p := range q.History {
		if p.Question == "" || p.Answer == "" || utf8.RuneCountInString(p.Question) > 500 ||
			utf8.RuneCountInString(p.Answer) > replyMaxRunes {
			return q, errUpstreamDecode
		}
	}
	return q, nil
}

func (m *mirror) dialogue(w http.ResponseWriter, r *http.Request) {
	body := readBody(w, r, 16384)
	if body == nil {
		return
	}
	q, err := parseSpoken(body)
	if err != nil {
		fail(w, 400, "问题格式无效")
		return
	}
	if reply := m.localAnswer(r.Context(), q.Text, q.History); reply != "" {
		_ = emitVoice(w, voiceEvent{State: "answer", Text: cleanReply(reply)})
		return
	}
	g := m.upstream
	ctx := r.Context()
	if g.office {
		job, done := m.officeJob.begin(ctx, true)
		if job == nil {
			_ = emitVoice(w, voiceEvent{State: "answer", Text: officeBusy})
			return
		}
		defer done()
		ctx = job
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(officeTimeout + time.Second))
	}
	req, err := g.chatRequest(ctx, question{Text: q.Text}, q.History, true)
	if err != nil {
		fail(w, 500, "模型配置无效")
		return
	}
	if g.key != "" {
		req.Header.Set("Authorization", "Bearer "+g.key)
	}
	req.Header.Set("Accept", "text/event-stream")
	if id := m.display.voiceID.Load(); g.mode == "hermes" && !g.office && id != nil {
		req.Header.Set("X-Hermes-Session-Id", *id)
	}
	started := time.Now()
	resp, err := g.client.Do(req)
	if err != nil {
		fail(w, 502, "连接中断，请再说一次")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		fail(w, 502, "暂时无法回答，请再说一次")
		return
	}
	first := true
	disconnected := false
	err = readChat(resp.Body, func(e voiceEvent) error {
		if first && (e.State == "partial" || e.State == "answer") {
			log.Printf("mirror voice first_text_ms=%d", time.Since(started).Milliseconds())
			first = false
		}
		if !g.office {
			return emitVoice(w, e)
		}
		// Silence closes the display but a submitted office job may still finish.
		if !disconnected && r.Context().Err() == nil {
			disconnected = emitVoice(w, e) != nil
		}
		return nil
	})
	if err != nil && r.Context().Err() == nil {
		log.Print("mirror voice stream interrupted")
		_ = emitVoice(w, voiceEvent{State: "error"})
	}
}

// Only assistant text and fixed, local labels reach the mirror. Discard
// tool arguments, previews, approval details, and provider metadata.
func readChat(body io.Reader, send func(voiceEvent) error) error {
	s := bufio.NewScanner(io.LimitReader(body, 256<<10))
	var text strings.Builder
	var last string
	var sent time.Time
	var reasoningStart time.Time
	reasoningStage := 0
	done := false
	var kind string
	for s.Scan() {
		if tag, ok := strings.CutPrefix(s.Text(), "event:"); ok {
			kind = strings.TrimSpace(tag)
			continue
		}
		if s.Text() == "" {
			kind = ""
			continue
		}
		line, ok := strings.CutPrefix(s.Text(), "data:")
		if !ok {
			continue
		}
		line = strings.TrimSpace(line)
		if kind == "hermes.tool.progress" {
			var tool struct{ Tool, Status string }
			if json.Unmarshal([]byte(line), &tool) == nil {
				switch tool.Status {
				case "running":
					if err := send(voiceEvent{State: "working", Text: taskPhrase(tool.Tool)}); err != nil {
						return err
					}
				case "completed", "done":
					if tool.Tool != "" {
						if err := send(voiceEvent{State: "step_done", Text: taskDonePhrase(tool.Tool)}); err != nil {
							return err
						}
					}
				}
			}
			continue
		}
		if kind != "" && kind != "message" {
			continue
		}
		if line == "[DONE]" {
			done = true
			break
		}
		var event struct {
			Error   json.RawMessage
			Choices []struct {
				Delta struct {
					Content          string
					ReasoningContent string `json:"reasoning_content"`
				}
				FinishReason string `json:"finish_reason"`
			}
		}
		if json.Unmarshal([]byte(line), &event) != nil || len(event.Error) > 0 {
			return errUpstreamDecode
		}
		if len(event.Choices) == 0 {
			continue
		}
		c := event.Choices[0]
		if c.FinishReason != "" && c.FinishReason != "stop" && c.FinishReason != "length" {
			return errUpstreamDecode
		}
		if c.FinishReason == "stop" || c.FinishReason == "length" {
			done = true
		}
		if c.Delta.ReasoningContent != "" && text.Len() == 0 {
			if msg := nextReasoningPhrase(&reasoningStart, &reasoningStage, time.Now()); msg != "" {
				if err := send(voiceEvent{State: "step", Text: msg}); err != nil {
					return err
				}
			}
		}
		if c.Delta.Content == "" {
			continue
		}
		text.WriteString(c.Delta.Content)
		if text.Len() > 8192 {
			return errUpstreamTooLarge
		}
		if !sent.IsZero() && time.Since(sent) < 75*time.Millisecond {
			continue
		}
		current := formatReply(text.String(), true)
		if current == "" || current == last {
			continue
		}
		if err := send(voiceEvent{State: "partial", Text: current}); err != nil {
			return err
		}
		last, sent = current, time.Now()
	}
	if err := s.Err(); err != nil {
		return err
	}
	final := cleanReply(text.String())
	if !done || final == "" {
		return errors.New("incomplete reply")
	}
	return send(voiceEvent{State: "answer", Text: final})
}

func nextReasoningPhrase(started *time.Time, stage *int, now time.Time) string {
	if started.IsZero() {
		*started = now
		*stage = 1
		return "正在理清思路…"
	}
	elapsed := now.Sub(*started)
	if *stage < 2 && elapsed >= 2500*time.Millisecond {
		*stage = 2
		return "还在仔细斟酌…"
	}
	if *stage < 3 && elapsed >= 6*time.Second {
		*stage = 3
		return "快整理好了…"
	}
	return ""
}
