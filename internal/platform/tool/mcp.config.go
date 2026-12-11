package tool

import (
	"errors"
	"strings"
)

type MCPConfig struct {
	URL             string
	ToolName        string
	ProtocolVersion string
}

// 解析MCPConfig
func ParseMCPConfig(endpoint map[string]any) (MCPConfig, error) {
	transport, ok := endpoint["transport"].(string)
	if _, provided := endpoint["transport"]; provided && !ok {
		return MCPConfig{}, errors.New("MCP transport must be a string")
	}
	switch strings.TrimSpace(transport) {
	case "", "http", "streamable_http":
		//HTTP 配置可以忽略transport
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
	return MCPConfig{
		rawURL, name, strings.TrimSpace(version),
	}, nil
}
