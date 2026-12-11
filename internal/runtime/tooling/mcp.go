package tooling

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	einomcp "github.com/cloudwego/eino-ext/components/tool/mcp"
	einotool "github.com/cloudwego/eino/components/tool"
	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	markmcp "github.com/mark3labs/mcp-go/mcp"

	platformtool "github.com/yz1qaq/asterflow/internal/platform/tool"
)

type mcpToolResult struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text,omitempty"`
	} `json:"content"`

	StructuredContent json.RawMessage `json:"structuredContent,omitempty"`
	IsError           bool            `json:"isError,omitempty"`
}

type mcpExecutor struct {
	config  platformtool.MCPConfig
	headers map[string]string
	client  *http.Client
}

func newMCPExecutor(
	httpClient *http.Client,
	cfg *platformtool.ToolConfig,
) (Executor, error) {
	// 将数据库中的通用端点配置转换为 MCP 专用配置。
	config, err := platformtool.ParseMCPConfig(cfg.EndpointConfig)
	if err != nil {
		return nil, err
	}

	// 组装执行器，实际建立 MCP 会话发生在 Execute 中。
	return &mcpExecutor{
		config:  config,
		headers: authHeaders(cfg.AuthConfig),
		client:  httpClient,
	}, nil
}

// 把远端工具返回的json结果返回为字符串
func formatMCPToolResult(raw json.RawMessage) (string, error) {
	var result mcpToolResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return "", fmt.Errorf("mcp decode tool result: %w", err)
	}
	//一个工具结果可能包含多段文本,按远端返回的顺序保留
	parts := make([]string, 0, len(result.Content)+1)
	for _, content := range result.Content {
		if content.Type == "text" && content.Text != "" {
			parts = append(parts, content.Text)
		}
	}
	//结构化结果的字段由远端工具决定,保留原始JSON
	if len(result.StructuredContent) > 0 && string(result.StructuredContent) != "null" {
		parts = append(parts, string(result.StructuredContent))
	}

	//例如工具只返回图片块时,保留完整结果,避免输出变成空字符串

	if len(parts) == 0 {
		parts = append(parts, string(raw))
	}
	output := strings.Join(parts, "\n")

	// 请求成功往返后，远端工具自身仍可能报告执行失败。
	if result.IsError {
		return "", fmt.Errorf("mcp tool error: %s", output)
	}
	return output, nil
}

// MCP SDK v0.58.0 发送关闭会话的 DELETE 时未附带配置的鉴权头。
type mcpSessionTransport struct {
	base     http.RoundTripper
	endpoint string
	headers  map[string]string
}

func (t mcpSessionTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method == http.MethodDelete && req.URL.String() == t.endpoint {
		req = req.Clone(req.Context())
		for name, value := range t.headers {
			req.Header.Set(name, value)
		}
	}
	return t.base.RoundTrip(req)
}

func (e *mcpExecutor) Execute(ctx context.Context, arguments json.RawMessage) (string, error) {
	if e.client == nil {
		return "", errors.New("MCP HTTP client is required")
	}
	// 每个工具版本独立携带凭据，复用 Registry 的连接池和出站策略。
	httpClient := *e.client
	if len(e.headers) > 0 {
		base := httpClient.Transport
		if base == nil {
			base = http.DefaultTransport
		}
		httpClient.Transport = mcpSessionTransport{base: base, endpoint: e.config.URL, headers: e.headers}
	}
	mcpClient, err := client.NewStreamableHttpClient(e.config.URL,
		transport.WithHTTPBasicClient(&httpClient), transport.WithHTTPHeaders(e.headers))
	if err != nil {
		return "", fmt.Errorf("create MCP streamable HTTP client: %w", err)
	}
	return e.runClient(ctx, mcpClient, arguments)
}

// runClient 拥有一次调用的会话。受控 stdio 测试和平台 HTTP 调用共用协议流程。
func (e *mcpExecutor) runClient(ctx context.Context, mcpClient *client.Client, arguments json.RawMessage) (output string, err error) {
	if e.config.ToolName == "" {
		return "", errors.New("mcp executor: empty tool_name")
	}
	if err := mcpClient.Start(ctx); err != nil {
		return "", fmt.Errorf("start MCP client: %w", err)
	}
	defer func() {
		if closeErr := mcpClient.Close(); closeErr != nil && err == nil {
			output, err = "", fmt.Errorf("close MCP client: %w", closeErr)
		}
	}()
	// 初始化会话，未指定协议版本时使用当前 SDK 的默认值。
	request := markmcp.InitializeRequest{}
	request.Params.ProtocolVersion = e.config.ProtocolVersion
	if request.Params.ProtocolVersion == "" {
		request.Params.ProtocolVersion = markmcp.LATEST_PROTOCOL_VERSION
	}
	request.Params.ClientInfo = markmcp.Implementation{Name: "asterflow", Version: "1.0"}
	if _, err := mcpClient.Initialize(ctx, request); err != nil {
		return "", fmt.Errorf("initialize MCP client: %w", err)
	}

	//查询服务器提供的工具,只保留当前工具版本配置的名称
	tools, err := einomcp.GetTools(ctx, &einomcp.Config{
		Cli:           mcpClient,
		ToolNameList:  []string{e.config.ToolName},
		CustomHeaders: e.headers, //eino框架调用时也会携带此headers
	})
	if err != nil {
		return "", fmt.Errorf("discover MCP tool %q: %w", e.config.ToolName, err)
	}
	if len(tools) != 1 {
		return "", fmt.Errorf("MCP tool %q was not advertised by the server", e.config.ToolName)
	}

	//GetTools的返回类型是[]BaseTool,执行前得取得InvokableTool接口
	invokable, ok := tools[0].(einotool.InvokableTool)
	if !ok {
		return "", fmt.Errorf("MCP tool %q is not invokable", e.config.ToolName)
	}

	//eino用工具名称和JSON参数发出tools/call
	result, err := invokable.InvokableRun(ctx, string(arguments))
	if err != nil {
		return "", err
	}

	// 5. 将远端返回的 MCP 结果交给上一步写好的函数。
	return formatMCPToolResult(json.RawMessage(result))
}
