package main

import (
	"strings"
	"testing"
)

func TestReplyPreservesNumbersAndLimitsSentences(t *testing.T) {
	for raw, want := range map[string]string{
		"1.5 升水。":                 "1.5 升水。",
		"3.14 是圆周率的近似值。":          "3.14 是圆周率的近似值。",
		"1. 保留 1.5。\n2. 保留 2.0。":  "保留 1.5。 保留 2.0。",
		"一。二！三？四。":                "一。二！三？",
		"版本 1.2.3。约 2.4 升。好了。结束。": "版本 1.2.3。约 2.4 升。好了。",
		strings.Repeat("字", 100):  strings.Repeat("字", 69) + "…",
	} {
		if got := cleanReply(raw); got != want {
			t.Errorf("cleanReply(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestReplyOmitsAddressesButKeepsMeaningfulWords(t *testing.T) {
	for raw, want := range map[string]string{
		"**BOSS** 请放心，事情已经办好。": "请放心，事情已经办好。",
		"Boss，今天有雨。":           "今天有雨。",
		"好，主人，我在。":             "我在。",
		"好的，主人。":               "好的。",
		"老板！\n晚点有雨。":           "晚点有雨。",
		"老板说明天出差。":             "老板说明天出差。",
		"主人的猫在窗边。":             "主人的猫在窗边。",
		"BOSS直聘是招聘平台。":         "BOSS直聘是招聘平台。",
		"这只猫的主人是谁？":            "这只猫的主人是谁？",
	} {
		if got := cleanReply(raw); got != want {
			t.Errorf("cleanReply(%q) = %q, want %q", raw, got, want)
		}
	}
}
