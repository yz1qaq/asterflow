// 本机桌面联调用的物流 Agent。卡片与 RPC 位于同一个 HTTP 服务。
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

const addr = "127.0.0.1:8093"

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/agent-card.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"name":"物流助手","description":"查询固定示例订单","version":"1.0","capabilities":{},"defaultInputModes":["text/plain"],"defaultOutputModes":["text/plain"],"skills":[{"id":"track","name":"物流查询","description":"查询订单 A2A-1001","tags":["logistics"]}],"supportedInterfaces":[{"protocolBinding":"JSONRPC","protocolVersion":"1.0","url":"http://%s/rpc"}]}`, addr)
	})
	mux.HandleFunc("POST /rpc", sendMessage)
	log.Printf("物流 Agent Card http://%s/.well-known/agent-card.json", addr)
	log.Fatal((&http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}).ListenAndServe())
}

func sendMessage(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID      json.RawMessage
		JSONRPC string
		Method  string
		Params  struct {
			Message struct {
				MessageID string
				Role      string
				Parts     []struct{ Text string }
			}
		}
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	reply := map[string]any{"jsonrpc": "2.0", "id": req.ID}
	switch {
	case req.JSONRPC != "2.0" || req.Method != "SendMessage":
		reply["error"] = map[string]any{"code": -32601, "message": "expected SendMessage"}
	case req.Params.Message.MessageID == "" || req.Params.Message.Role != "ROLE_USER" || len(req.Params.Message.Parts) == 0:
		reply["error"] = map[string]any{"code": -32602, "message": "invalid message"}
	default:
		text := "未找到该订单"
		if strings.Contains(req.Params.Message.Parts[0].Text, "A2A-1001") {
			text = "订单 A2A-1001 已发货"
		}
		reply["result"] = map[string]any{"message": map[string]any{"messageId": uuid.NewString(), "role": "ROLE_AGENT", "parts": []map[string]string{{"text": text}}}}
	}
	_ = json.NewEncoder(w).Encode(reply)
}
