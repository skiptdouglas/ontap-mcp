package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
)

const redactedValue = "[REDACTED]"

var sensitiveKeySubstrings = []string{
	"password",
	"passwd",
	"passphrase",
	"secret",
	"token",
	"credential",
	"authorization",
	"apikey",
	"privatekey",
	"cookie",
}

var (
	authSchemeRe = regexp.MustCompile(`(?i)\b(Bearer|Basic)\s+[A-Za-z0-9._~+/=-]+`)
	jsonFieldRe  = regexp.MustCompile(`"([^"]+)"(\s*:\s*)(?:"(?:[^"\\]|\\.)*(?:"|$)|[^,}\]\s{\["]+)`)
	kvPairRe     = regexp.MustCompile(`(?i)\b([a-z0-9_.-]+)(\s*=\s*)([^\s&;,"']+)`)
	headerLineRe = regexp.MustCompile(`(?m)^([A-Za-z0-9-]+)(\s*:\s*)(.+)$`)
)

func isSensitiveKey(key string) bool {
	norm := strings.NewReplacer("-", "", "_", "", ".", "").Replace(strings.ToLower(strings.TrimSpace(key)))
	if norm == "" || norm == "progresstoken" {
		return false
	}
	for _, sub := range sensitiveKeySubstrings {
		if strings.Contains(norm, sub) {
			return true
		}
	}
	return false
}

// redactHeaders returns a shallow clone of h with sensitive header values replaced by [REDACTED].
func redactHeaders(h http.Header) http.Header {
	out := make(http.Header, len(h))
	for k, vals := range h {
		if isSensitiveKey(k) {
			out[k] = []string{redactedValue}
			continue
		}
		cloned := make([]string, len(vals))
		for i, v := range vals {
			cloned[i] = redactAuthSchemes(v)
		}
		out[k] = cloned
	}
	return out
}

// redactBody sanitizes sensitive fields in JSON, SSE, or raw/truncated text HTTP bodies.
func redactBody(body []byte) string {
	if len(bytes.TrimSpace(body)) == 0 {
		return string(body)
	}

	var parsed any
	if err := json.Unmarshal(body, &parsed); err == nil {
		redacted, _ := redactJSONValue(parsed)
		if encoded, err := marshalCompact(redacted); err == nil {
			return encoded
		}
	}

	if looksLikeSSE(body) {
		return redactSSE(string(body))
	}

	return redactRawText(string(body))
}

func looksLikeSSE(body []byte) bool {
	for line := range strings.SplitSeq(string(body), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "data:") {
			return true
		}
	}
	return false
}

func redactSSE(raw string) string {
	lines := strings.Split(raw, "\n")
	for i, line := range lines {
		trimmed := strings.TrimRight(line, "\r")
		if after, ok := strings.CutPrefix(trimmed, "data:"); ok {
			leadingSpace := ""
			payload := after
			if strings.HasPrefix(payload, " ") {
				leadingSpace = " "
				payload = payload[1:]
			}
			redacted := redactBody([]byte(payload))
			suffix := ""
			if strings.HasSuffix(line, "\r") {
				suffix = "\r"
			}
			lines[i] = "data:" + leadingSpace + redacted + suffix
		}
	}
	return strings.Join(lines, "\n")
}

func redactJSONValue(v any) (any, bool) {
	switch val := v.(type) {
	case map[string]any:
		changed := false
		out := make(map[string]any, len(val))
		for k, child := range val {
			if isSensitiveKey(k) {
				out[k] = redactedValue
				changed = true
				continue
			}
			rc, c := redactJSONValue(child)
			if c {
				changed = true
			}
			out[k] = rc
		}
		return out, changed
	case []any:
		changed := false
		out := make([]any, len(val))
		for i, item := range val {
			ri, c := redactJSONValue(item)
			if c {
				changed = true
			}
			out[i] = ri
		}
		return out, changed
	case string:
		return redactJSONString(val)
	default:
		return v, false
	}
}

func redactJSONString(s string) (string, bool) {
	trimmed := strings.TrimSpace(s)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var nested any
		if err := json.Unmarshal([]byte(trimmed), &nested); err == nil {
			redacted, changed := redactJSONValue(nested)
			if changed {
				if encoded, err := marshalCompact(redacted); err == nil {
					return encoded, true
				}
			}
		}
	}
	redacted := redactAuthSchemes(s)
	return redacted, redacted != s
}

func redactRawText(s string) string {
	s = jsonFieldRe.ReplaceAllStringFunc(s, func(match string) string {
		parts := jsonFieldRe.FindStringSubmatch(match)
		if len(parts) < 3 || !isSensitiveKey(parts[1]) {
			return match
		}
		return `"` + parts[1] + `"` + parts[2] + `"` + redactedValue + `"`
	})
	s = headerLineRe.ReplaceAllStringFunc(s, func(match string) string {
		parts := headerLineRe.FindStringSubmatch(match)
		if len(parts) < 4 || !isSensitiveKey(parts[1]) {
			return match
		}
		return parts[1] + parts[2] + redactedValue
	})
	s = kvPairRe.ReplaceAllStringFunc(s, func(match string) string {
		parts := kvPairRe.FindStringSubmatch(match)
		if len(parts) < 4 || !isSensitiveKey(parts[1]) {
			return match
		}
		return parts[1] + parts[2] + redactedValue
	})
	return redactAuthSchemes(s)
}

func redactAuthSchemes(s string) string {
	return authSchemeRe.ReplaceAllString(s, "$1 "+redactedValue)
}

func marshalCompact(v any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}
