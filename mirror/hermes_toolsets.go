package main

import "strings"

// An explicit empty list is safe. An unknown envelope or a partially decoded
// list cannot establish which capabilities the gateway has enabled.
func extractEnabledToolsets(raw any) ([]string, bool) {
	count := -1.0
	if envelope, ok := raw.(map[string]any); ok {
		if platform, present := envelope["platform"]; present && platform != "api_server" {
			return nil, false
		}
		// Hermes 1.1 identifies the API server's catalog by both fields.
		if data, present := envelope["data"]; present {
			items, list := data.([]any)
			if !list || envelope["object"] != "list" || envelope["platform"] != "api_server" {
				return nil, false
			}
			for _, item := range items {
				entry, _ := item.(map[string]any)
				if _, explicit := entry["enabled"].(bool); !explicit {
					return nil, false
				}
			}
		}
		raw = nil
		for key, value := range envelope {
			switch key {
			case "toolsets", "enabled_toolsets", "data":
				if raw != nil || value == nil {
					return nil, false
				}
				raw = value
			case "object", "version", "platform":
				if _, ok := value.(string); !ok {
					return nil, false
				}
			case "count":
				var valid bool
				count, valid = value.(float64)
				if !valid || count < 0 {
					return nil, false
				}
			default:
				return nil, false
			}
		}
	}
	var enabled []string
	switch entries := raw.(type) {
	case []any:
		if (count >= 0 && count != float64(len(entries))) || !readToolList(entries, &enabled) {
			return nil, false
		}
	case map[string]any:
		if len(entries) == 0 || (count >= 0 && count != float64(len(entries))) {
			return nil, false
		}
		for name, value := range entries {
			if strings.TrimSpace(name) == "" {
				return nil, false
			}
			switch v := value.(type) {
			case bool:
				if v {
					enabled = append(enabled, name)
				}
			case []any:
				if len(v) > 0 {
					enabled = append(enabled, name)
				}
				if !readToolList(v, &enabled) {
					return nil, false
				}
			case map[string]any:
				if !readToolEntry(name, v, &enabled) {
					return nil, false
				}
			default:
				return nil, false
			}
		}
	default:
		return nil, false
	}
	return enabled, true
}

func readToolList(items []any, enabled *[]string) bool {
	for _, item := range items {
		switch entry := item.(type) {
		case string:
			if strings.TrimSpace(entry) == "" {
				return false
			}
			*enabled = append(*enabled, entry)
		case map[string]any:
			if !readToolEntry("", entry, enabled) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func readToolEntry(name string, entry map[string]any, enabled *[]string) bool {
	for _, key := range []string{"name", "id", "toolset"} {
		if raw, found := entry[key]; found {
			s, ok := raw.(string)
			if !ok || strings.TrimSpace(s) == "" || (name != "" && name != s) {
				return false
			}
			name = s
		}
	}
	if name == "" {
		return false
	}
	active, specified := true, false
	for _, key := range []string{"enabled", "active", "disabled"} {
		if raw, found := entry[key]; found {
			b, ok := raw.(bool)
			if key == "disabled" {
				b = !b
			}
			if !ok || (specified && b != active) {
				return false
			}
			active, specified = b, true
		}
	}
	if active {
		*enabled = append(*enabled, name)
	}
	if raw, found := entry["tools"]; found && active {
		items, ok := raw.([]any)
		return ok && readToolList(items, enabled)
	}
	return true
}
