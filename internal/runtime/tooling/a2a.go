// Adapted from Q1mi/kbot (Apache-2.0), fixed Final revision in THIRD_PARTY.md.
package tooling

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/yz1qaq/asterflow/internal/platform/tool"
)

// a2aExecutor 通过 A2A v1 JSON-RPC binding 调用外部 Agent。
// 工具版本保存卡片地址，Engine 通过统一的 Executor 接口调度。
type a2aExecutor struct {
	client  *http.Client
	cardURL string
	headers map[string]string
}

func newA2AExecutor(client *http.Client, cfg *tool.ToolConfig) Executor {
	return &a2aExecutor{
		client:  client,
		cardURL: tool.NetworkEndpointURL(cfg.SourceType, cfg.EndpointConfig),
		headers: authHeaders(cfg.AuthConfig),
	}
}

// AgentCard 是 A2A v1 的最小能力描述。supportedInterfaces 是按偏好排序的数组。
type AgentCard struct {
	Name                string         `json:"name"`
	SupportedInterfaces []a2aInterface `json:"supportedInterfaces"`
}

type a2aInterface struct {
	URL             string `json:"url"`
	ProtocolBinding string `json:"protocolBinding"`
	ProtocolVersion string `json:"protocolVersion"`
	Tenant          string `json:"tenant,omitempty"`
}

func (e *a2aExecutor) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	if e.cardURL == "" {
		return "", fmt.Errorf("a2a tool: empty card_url")
	}

	// 卡片发现和 RPC 共用一次执行的超时与取消信号。
	if e.client.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, e.client.Timeout)
		defer cancel()
	}
	// 1. 取 AgentCard。
	card, err := e.fetchCard(ctx)
	if err != nil {
		return "", fmt.Errorf("fetch agent card: %w", err)
	}

	// 2. 按 AgentCard 顺序选择第一个 JSONRPC binding。
	iface, err := selectJSONRPCInterface(card.SupportedInterfaces)
	if err != nil {
		return "", err
	}
	if err := tool.ValidateA2AInterfaceURL(e.cardURL, iface.URL); err != nil {
		return "", err
	}

	// 3. 把普通 Tool 参数归一化成 SendMessageRequest。调用方也可以直接传完整 message 对象。
	params, err := buildSendMessageParams(args, iface.Tenant)
	if err != nil {
		return "", err
	}
	result, err := e.rpcCall(ctx, iface, "SendMessage", params)
	if err != nil {
		return "", err
	}
	return string(result), nil
}

func (e *a2aExecutor) fetchCard(ctx context.Context) (*AgentCard, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.cardURL, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range e.headers {
		req.Header.Set(k, v)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := readToolResponse(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read agent card: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("card endpoint returned %d", resp.StatusCode)
	}
	var card AgentCard
	if err := json.Unmarshal(body, &card); err != nil {
		return nil, err
	}
	return &card, nil
}

func selectJSONRPCInterface(interfaces []a2aInterface) (a2aInterface, error) {
	for _, iface := range interfaces {
		if strings.EqualFold(iface.ProtocolBinding, "JSONRPC") && iface.URL != "" {
			return iface, nil
		}
	}
	return a2aInterface{}, fmt.Errorf("remote agent has no A2A JSONRPC interface")
}

func buildSendMessageParams(args json.RawMessage, tenant string) (map[string]any, error) {
	var input map[string]any
	decoder := json.NewDecoder(bytes.NewReader(args))
	// 保留完整 Message 里 metadata、data 等字段的大整数精度。
	decoder.UseNumber()
	if !json.Valid(args) {
		return nil, fmt.Errorf("invalid A2A arguments")
	}
	if err := decoder.Decode(&input); err != nil {
		return nil, fmt.Errorf("parse a2a args: %w", err)
	}

	// 高级调用方可直接传 A2A Message 对象以及 configuration/metadata。
	if msg, ok := input["message"].(map[string]any); ok {
		if _, exists := msg["messageId"]; !exists {
			msg["messageId"] = uuid.NewString()
		}
		if _, exists := msg["role"]; !exists {
			msg["role"] = "ROLE_USER"
		}
		if tenant != "" {
			input["tenant"] = tenant
		}
		return input, nil
	}

	text := ""
	for _, key := range []string{"message", "text", "prompt", "input"} {
		if value, ok := input[key].(string); ok && value != "" {
			text = value
			break
		}
	}
	if text == "" {
		b, err := json.Marshal(input)
		if err != nil {
			return nil, fmt.Errorf("marshal a2a message: %w", err)
		}
		text = string(b)
	}

	params := map[string]any{
		"message": map[string]any{
			"role":      "ROLE_USER",
			"parts":     []map[string]any{{"text": text}},
			"messageId": uuid.NewString(),
		},
	}
	if tenant != "" {
		params["tenant"] = tenant
	}
	return params, nil
}

type jsonRPCRequest struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      int            `json:"id"`
	Method  string         `json:"method"`
	Params  map[string]any `json:"params"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int             `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (e *a2aExecutor) rpcCall(ctx context.Context, iface a2aInterface, method string, params map[string]any) (json.RawMessage, error) {
	reqBody, err := json.Marshal(jsonRPCRequest{JSONRPC: "2.0", ID: 1, Method: method, Params: params})
	if err != nil {
		return nil, fmt.Errorf("marshal jsonrpc request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, iface.URL, bytes.NewReader(reqBody))
	if err != nil {
		return nil, err
	}
	for k, v := range e.headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Content-Type", "application/json")
	if iface.ProtocolVersion != "" {
		req.Header.Set("A2A-Version", iface.ProtocolVersion)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := readToolResponse(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read jsonrpc response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("a2a endpoint returned HTTP %d", resp.StatusCode)
	}

	var rpcResp jsonRPCResponse
	if err := json.Unmarshal(body, &rpcResp); err != nil {
		return nil, fmt.Errorf("parse jsonrpc response: %w", err)
	}
	if rpcResp.JSONRPC != "2.0" || rpcResp.ID != 1 {
		return nil, fmt.Errorf("invalid A2A JSON-RPC response version or id")
	}
	if rpcResp.Error != nil {
		return nil, fmt.Errorf("a2a rpc error %d: %s", rpcResp.Error.Code, rpcResp.Error.Message)
	}
	if len(rpcResp.Result) == 0 || string(rpcResp.Result) == "null" {
		return nil, fmt.Errorf("missing A2A JSON-RPC result")
	}
	return rpcResp.Result, nil
}
