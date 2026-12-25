package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"sync"
	"time"
)

// The API server resolves this original ID to the live continuation after
// compaction. Only a dedicated, explicitly opted-in gateway may use this ID.
const (
	officeSession = "askmirror-office-main"
	officeTimeout = 5 * time.Minute
	officeBusy    = "上一件事还在忙呢，想停下就叫我停下。"
)

func checkOfficeTools(enabled []string, out io.Writer) error {
	for _, tool := range []string{"terminal", "file", "skills", "web", "cronjob"} {
		if !slices.Contains(enabled, tool) {
			return fmt.Errorf("office gateway missing %s", tool)
		}
	}
	fmt.Fprintf(out, "hermes toolsets: office shared session, enabled=%d\n", len(enabled))
	return nil
}

func taskPhrase(tool string) string {
	switch tool {
	case "web_search":
		return "我去查一查"
	case "web_extract", "browser_exec":
		return "我打开页面看看"
	case "read_file", "search_files":
		return "我翻一翻资料"
	case "write_file", "patch":
		return "我来整理一下"
	case "skill_view", "skills_list":
		return "我翻一下常用手册"
	case "cronjob_manage":
		return "我来安排提醒"
	case "terminal":
		return "我在本地查一下"
	default:
		return "我这就去办"
	}
}

func taskDonePhrase(tool string) string {
	switch tool {
	case "web_search":
		return "查到些公开信息，正在核对…"
	case "web_extract", "browser_exec":
		return "页面看完了，正在整理…"
	case "read_file", "search_files":
		return "资料翻完了，正在整理…"
	case "write_file", "patch":
		return "内容整理好了，快说给你听…"
	case "skill_view", "skills_list":
		return "手册看好了，继续往下查…"
	case "cronjob_manage":
		return "安排好了，马上告诉你…"
	case "terminal":
		return "本地核对完了，正在整理回答…"
	default:
		return "这一步办好了，继续整理…"
	}
}

// Only one writer may advance the shared conversation. Voice interaction has
// a shorter lifetime than a task. A new listener can still check the weather
// or explicitly cancel the outstanding request.
type officeJob struct {
	mu     sync.Mutex
	cancel context.CancelFunc
}

func (j *officeJob) begin(ctx context.Context, voice bool) (context.Context, func()) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.cancel != nil || ctx.Err() != nil {
		return nil, nil
	}
	if voice {
		ctx = context.WithoutCancel(ctx)
	}
	job, cancel := context.WithTimeout(ctx, officeTimeout)
	j.cancel = cancel
	return job, func() {
		cancel()
		j.mu.Lock()
		j.cancel = nil
		j.mu.Unlock()
	}
}

func (j *officeJob) active() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.cancel != nil
}

func (j *officeJob) stop() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.cancel == nil {
		return "手边已经停好啦，说吧。"
	}
	j.cancel()
	return "好，我先停下来了，已请求中止，办好的部分就先留着。"
}
