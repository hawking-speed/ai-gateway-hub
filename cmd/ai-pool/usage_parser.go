package main

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"time"
)

type parsedUsage struct {
	Input     int64
	Reasoning int64
	Output    int64
	Total     int64
}

func parseUsageJSON(raw []byte) (parsedUsage, bool) {
	if len(raw) == 0 {
		return parsedUsage{}, false
	}
	var obj struct {
		Usage *struct {
			PromptTokens            int64 `json:"prompt_tokens"`
			CompletionTokens        int64 `json:"completion_tokens"`
			InputTokens             int64 `json:"input_tokens"`
			OutputTokens            int64 `json:"output_tokens"`
			TotalTokens             int64 `json:"total_tokens"`
			CompletionTokensDetails *struct {
				ReasoningTokens int64 `json:"reasoning_tokens"`
			} `json:"completion_tokens_details"`
			OutputTokensDetails *struct {
				ReasoningTokens int64 `json:"reasoning_tokens"`
			} `json:"output_tokens_details"`
		} `json:"usage"`
		Response *struct {
			Usage *struct {
				InputTokens         int64 `json:"input_tokens"`
				OutputTokens        int64 `json:"output_tokens"`
				TotalTokens         int64 `json:"total_tokens"`
				OutputTokensDetails *struct {
					ReasoningTokens int64 `json:"reasoning_tokens"`
				} `json:"output_tokens_details"`
			} `json:"usage"`
		} `json:"response"`
		UsageMetadata *struct {
			PromptTokenCount     int64 `json:"promptTokenCount"`
			CandidatesTokenCount int64 `json:"candidatesTokenCount"`
			ThoughtsTokenCount   int64 `json:"thoughtsTokenCount"`
			TotalTokenCount      int64 `json:"totalTokenCount"`
		} `json:"usageMetadata"`
	}
	if json.Unmarshal(raw, &obj) != nil {
		return parsedUsage{}, false
	}
	if obj.Usage != nil {
		u := obj.Usage
		inT := u.PromptTokens
		if inT == 0 {
			inT = u.InputTokens
		}
		outT := u.CompletionTokens
		if outT == 0 {
			outT = u.OutputTokens
		}
		var reasT int64
		if u.CompletionTokensDetails != nil {
			reasT = u.CompletionTokensDetails.ReasoningTokens
		} else if u.OutputTokensDetails != nil {
			reasT = u.OutputTokensDetails.ReasoningTokens
		}
		tot := u.TotalTokens
		if tot == 0 {
			tot = inT + outT
		}
		if tot > 0 || inT > 0 || outT > 0 {
			return parsedUsage{Input: inT, Reasoning: reasT, Output: outT, Total: tot}, true
		}
	}
	if obj.Response != nil && obj.Response.Usage != nil {
		u := obj.Response.Usage
		var reasT int64
		if u.OutputTokensDetails != nil {
			reasT = u.OutputTokensDetails.ReasoningTokens
		}
		tot := u.TotalTokens
		if tot == 0 {
			tot = u.InputTokens + u.OutputTokens
		}
		if tot > 0 || u.InputTokens > 0 || u.OutputTokens > 0 {
			return parsedUsage{Input: u.InputTokens, Reasoning: reasT, Output: u.OutputTokens, Total: tot}, true
		}
	}
	if obj.UsageMetadata != nil {
		m := obj.UsageMetadata
		tot := m.TotalTokenCount
		if tot == 0 {
			tot = m.PromptTokenCount + m.CandidatesTokenCount + m.ThoughtsTokenCount
		}
		if tot > 0 {
			return parsedUsage{Input: m.PromptTokenCount, Reasoning: m.ThoughtsTokenCount, Output: m.CandidatesTokenCount, Total: tot}, true
		}
	}
	return parsedUsage{}, false
}

func estimateModelCostUSD(model string, u parsedUsage) float64 {
	m := strings.ToLower(model)
	inM := float64(u.Input) / 1e6
	outM := float64(u.Output+u.Reasoning) / 1e6
	switch {
	case strings.Contains(m, "claude") && strings.Contains(m, "opus"):
		return inM*15.0 + outM*75.0
	case strings.Contains(m, "claude") && strings.Contains(m, "sonnet"):
		return inM*3.0 + outM*15.0
	case strings.Contains(m, "claude") && strings.Contains(m, "haiku"):
		return inM*0.8 + outM*4.0
	case strings.HasPrefix(m, "gpt-6") || strings.HasPrefix(m, "gpt-5") || strings.Contains(m, "codex"):
		if strings.Contains(m, "mini") || strings.Contains(m, "nano") {
			return inM*0.40 + outM*1.60
		}
		return inM*2.50 + outM*10.0
	case strings.HasPrefix(m, "o3") || strings.HasPrefix(m, "o4"):
		return inM*2.00 + outM*8.0
	case strings.Contains(m, "lite"):
		return inM*0.10 + outM*0.40
	case strings.Contains(m, "flash"):
		return inM*0.30 + outM*2.50
	default:
		return inM*1.25 + outM*10.0
	}
}

type streamUsageInspector struct {
	isSSE      bool
	startTime  time.Time
	firstByte  time.Time
	lineBuf    bytes.Buffer
	nonSSEBuf  bytes.Buffer
	usage      parsedUsage
	hasUsage   bool
	errSnippet string
}

func newStreamUsageInspector(contentType string, start time.Time) *streamUsageInspector {
	return &streamUsageInspector{
		isSSE:     strings.Contains(strings.ToLower(contentType), "text/event-stream"),
		startTime: start,
	}
}

func (si *streamUsageInspector) onChunk(p []byte) {
	if len(p) == 0 {
		return
	}
	if si.firstByte.IsZero() {
		si.firstByte = time.Now()
	}
	if si.isSSE {
		si.lineBuf.Write(p)
		for {
			b := si.lineBuf.Bytes()
			nl := bytes.IndexByte(b, '\n')
			if nl < 0 {
				if si.lineBuf.Len() > 256*1024 {
					si.lineBuf.Reset()
				}
				break
			}
			line := bytes.TrimSpace(b[:nl])
			si.lineBuf.Next(nl + 1)
			if bytes.HasPrefix(line, []byte("data:")) {
				payload := bytes.TrimSpace(line[5:])
				if len(payload) > 2 && payload[0] == '{' && (bytes.Contains(payload, []byte(`"usage"`)) || bytes.Contains(payload, []byte(`"usageMetadata"`))) {
					if u, ok := parseUsageJSON(payload); ok {
						si.usage = u
						si.hasUsage = true
					}
				}
			}
		}
		return
	}
	// Non-SSE: keep up to 256 KiB for usage / error parsing
	if si.nonSSEBuf.Len() < 256*1024 {
		rem := 256*1024 - si.nonSSEBuf.Len()
		if len(p) > rem {
			si.nonSSEBuf.Write(p[:rem])
		} else {
			si.nonSSEBuf.Write(p)
		}
	}
}

func (si *streamUsageInspector) finalize(status int) (ttftMs int64, durMs int64, u parsedUsage, snippet string) {
	now := time.Now()
	durMs = now.Sub(si.startTime).Milliseconds()
	if !si.firstByte.IsZero() {
		ttftMs = si.firstByte.Sub(si.startTime).Milliseconds()
	} else {
		ttftMs = durMs
	}
	if !si.isSSE && si.nonSSEBuf.Len() > 0 {
		if parsed, ok := parseUsageJSON(si.nonSSEBuf.Bytes()); ok {
			si.usage = parsed
			si.hasUsage = true
		}
		if status < 200 || status >= 300 {
			s := strings.TrimSpace(si.nonSSEBuf.String())
			if len(s) > 320 {
				s = s[:320]
			}
			snippet = s
		}
	}
	return ttftMs, durMs, si.usage, snippet
}

// copyStreamingInspect streams bytes immediately to w while inspecting TTFT & usage.
func copyStreamingInspect(w io.Writer, flusher interface{ Flush() }, src io.Reader, si *streamUsageInspector) {
	buf := make([]byte, 32*1024)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			si.onChunk(chunk)
			if _, werr := w.Write(chunk); werr != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}

// ensureStreamUsageOption injects stream_options.include_usage=true for OpenAI streaming chat completions
// so GPT / fallback upstreams report exact token counts even on streaming calls.
func ensureStreamUsageOption(path string, body []byte) []byte {
	if !strings.HasSuffix(path, "/chat/completions") || len(body) == 0 || !bytes.Contains(body, []byte(`"stream"`)) {
		return body
	}
	var obj map[string]any
	if json.Unmarshal(body, &obj) != nil {
		return body
	}
	st, ok := obj["stream"].(bool)
	if !ok || !st {
		return body
	}
	if _, exists := obj["stream_options"]; !exists {
		obj["stream_options"] = map[string]any{"include_usage": true}
		if out, err := json.Marshal(obj); err == nil {
			return out
		}
	}
	return body
}
