# G09 ENG-020 MCP 工具端点配置

2026-12-02 核对 GitHub main 为 G07 的 a195f3d，G08 已本地验收和提交，尚无远程 PR。本批配置校验只依赖 G07 的 Tool Service，在主分支源码副本中可独立练习。正式 G09 后续以已合并的 G08 为基线。

固定 Final 的 Streamable HTTP JSON、SSE 和工具错误回归已在本机回环通过。平台公开工具配置使用 Streamable HTTP，保留 http 别名；省略 transport 且带 URL 时使用同一传输。主进程对 stdio 的配置保持拒绝，stdio 依固定 Final 走受控的独立测试或连接器边界。后续实现使用固定版本的 MCP SDK 与 Eino MCP Adapter 完成会话初始化、发现、执行和关闭。

本批把必要字段的校验移到注册、追加版本及读取执行配置的公共入口。工具版本仍以已有 endpoint_config 存储。注册名称提供给 Agent，tool_name 指向 MCP Server 返回的目标函数。URL 和地址策略复用 EndpointPolicy，协议版本缺省稍后由 SDK 填充。

## 学员写入

新增 internal/platform/tool/mcp_config.go。

```go
package tool

import (
	"errors"
	"strings"
)

// MCPConfig 是控制面与执行器共用的远程 MCP 工具配置。
type MCPConfig struct {
	URL             string
	ToolName        string
	ProtocolVersion string
}

func ParseMCPConfig(endpoint map[string]any) (MCPConfig, error) {
	transport, ok := endpoint["transport"].(string)
	if _, provided := endpoint["transport"]; provided && !ok {
		return MCPConfig{}, errors.New("MCP transport must be a string")
	}
	switch strings.TrimSpace(transport) {
	case "", "http", "streamable_http":
		// 已有 HTTP 配置可以省略 transport，http 是同一种传输的别名。
	case "stdio":
		return MCPConfig{}, errors.New("MCP stdio is disabled in app/worker; deploy an isolated connector runner and use streamable_http")
	default:
		return MCPConfig{}, errors.New("unsupported MCP transport; use streamable_http")
	}

	rawURL, _ := endpoint["url"].(string)
	if strings.TrimSpace(rawURL) == "" {
		return MCPConfig{}, errors.New("MCP endpoint url is required")
	}

	name := strings.TrimSpace(stringValue(endpoint["tool_name"]))
	if name == "" {
		return MCPConfig{}, errors.New("MCP tool_name is required")
	}

	version, ok := endpoint["protocol_version"].(string)
	if _, provided := endpoint["protocol_version"]; provided && !ok {
		return MCPConfig{}, errors.New("MCP protocol_version must be a string")
	}
	// 允许省略协议版本，下一步由 MCP SDK 提供默认版本。
	return MCPConfig{URL: rawURL, ToolName: name, ProtocolVersion: strings.TrimSpace(version)}, nil
}
```

修改 internal/platform/tool/endpoint_policy.go 的 validateToolEndpoints。

```diff
--- a/internal/platform/tool/endpoint_policy.go
+++ b/internal/platform/tool/endpoint_policy.go
@@ -128,13 +128,9 @@
    case "rest_api":
        fields = []string{"url"}
    case "mcp_server":
-       transport, _ := endpoint["transport"].(string)
-       // 未指定传输方式和 URL 时，按 MCP 默认的 stdio 处理。
-       if transport == "" && strings.TrimSpace(stringValue(endpoint["url"])) == "" {
-           transport = "stdio"
-       }
-       if transport == "stdio" {
-           return fmt.Errorf("MCP stdio is disabled in app/worker; deploy an isolated connector runner and use streamable_http")
+       // 先确认传输与远端工具名称，再走共用的 URL 和 Host 检查。
+       if _, err := ParseMCPConfig(endpoint); err != nil {
+           return err
        }
        fields = []string{"url"}
    case "a2a":
```


## 验收

测试由助手编写。在练习副本运行 `go test -race ./internal/platform/tool`。原实现可复现缺工具名和无效 transport 仍成功，候选通过端点子用例与包测试。本批只验证配置策略，不访问网络端点或注册真实外部工具。下一批连接 MCP SDK 与 Eino。

```go
package tool

import (
	"strings"
	"testing"
)

func TestMCPEndpointConfig(t *testing.T) {
	const publicURL = "https://93.184.216.34/mcp"
	policy := NewEndpointPolicy(nil, false)
	for _, tc := range []struct {
		name     string
		endpoint map[string]any
		want     string
	}{
		{"streamable HTTP", map[string]any{"transport": "streamable_http", "url": publicURL, "tool_name": "get_order", "protocol_version": "2025-11-25"}, ""},
		{"URL defaults to HTTP", map[string]any{"url": publicURL, "tool_name": "get_order"}, ""},
		{"http alias", map[string]any{"transport": "http", "url": publicURL, "tool_name": "get_order"}, ""},
		{"missing tool name", map[string]any{"url": publicURL}, "tool_name"},
		{"empty tool name", map[string]any{"url": publicURL, "tool_name": "  "}, "tool_name"},
		{"missing URL", map[string]any{"transport": "streamable_http", "tool_name": "get_order"}, "url"},
		{"invalid transport type", map[string]any{"transport": false, "url": publicURL, "tool_name": "get_order"}, "transport"},
		{"invalid protocol field", map[string]any{"url": publicURL, "tool_name": "get_order", "protocol_version": 42}, "protocol_version"},
		{"unsupported transport", map[string]any{"transport": "sse", "url": publicURL, "tool_name": "get_order"}, "transport"},
		{"stdio stays disabled", map[string]any{"transport": "stdio", "url": publicURL, "tool_name": "get_order"}, "stdio is disabled"},
		{"private address", map[string]any{"url": "http://127.0.0.1:8080/mcp", "tool_name": "get_order"}, "private or local"},
		{"query on public config", map[string]any{"url": publicURL + "?fixture=1", "tool_name": "get_order"}, "query or fragment"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := policy.validateConfig(t.Context(), "mcp_server", tc.endpoint)
			if tc.want == "" && err != nil {
				t.Fatal(err)
			}
			if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
		})
	}
}
```
