// Package mockchat implements both OpenAI completion transports for the local fixtures.
package mockchat

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

func Respond(w http.ResponseWriter, model string, streaming bool, message map[string]any, finish string, usage map[string]any) {
	now := time.Now()
	id := fmt.Sprintf("chatcmpl-asterflow-%d", now.UnixNano())
	if !streaming {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": id, "created": now.Unix(), "object": "chat.completion", "model": model,
			"choices": []map[string]any{{"index": 0, "message": message, "finish_reason": finish}}, "usage": usage,
		})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	send := func(delta map[string]any, reason any) error {
		chunk := map[string]any{
			"id": id, "created": now.Unix(), "object": "chat.completion.chunk", "model": model,
			"choices": []map[string]any{{"index": 0, "delta": delta, "finish_reason": reason}},
		}
		if reason != nil {
			chunk["usage"] = usage
		}
		data, err := json.Marshal(chunk)
		if err != nil {
			return err
		}
		if _, err = fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
			return err
		}
		return http.NewResponseController(w).Flush()
	}
	if send(map[string]any{"role": "assistant"}, nil) != nil {
		return
	}
	if calls, ok := message["tool_calls"].([]map[string]any); ok {
		for i, call := range calls {
			call["index"] = i
		}
		if send(map[string]any{"tool_calls": calls}, nil) != nil {
			return
		}
	} else if value, ok := message["content"].(string); ok {
		text := []rune(value)
		for len(text) > 0 {
			n := min(len(text), 20)
			if send(map[string]any{"content": string(text[:n])}, nil) != nil {
				return
			}
			text = text[n:]
		}
	}
	if send(map[string]any{}, finish) != nil {
		return
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
}
