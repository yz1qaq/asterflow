package tooling

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/yz1qaq/asterflow/internal/platform/tool"
)

var ErrSensitiveToolRequiresApproval = errors.New("sensitive tool requires approval")

type ExecutorFunc func(ctx context.Context, args json.RawMessage) (string, error)

type ToolVersionLoader interface {
	GetToolConfigByVersion(ctx context.Context, workspaceId, versionID string) (*tool.ExecutionConfig, error)
}

func (f ExecutorFunc) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	return f(ctx, args)
}

type BuiltTool struct {
	KBScoped    bool
	ToolID      string
	VersionID   string
	Executor    Executor
	InputSchema map[string]any
}

type Registry struct {
	client   *http.Client
	sdk      map[string]Executor
	versions ToolVersionLoader
	sandbox  SandboxRunner
}

func NewRegistry(policy *tool.EndpointPolicy) (*Registry, error) {
	client, err := policy.HTTPClient(30 * time.Second)
	if err != nil {
		return nil, err
	}
	return &Registry{client: client, sdk: make(map[string]Executor)}, nil
}

// ConfigureVersionLoader 在启动时设置按版本读取配置的服务。
func (r *Registry) ConfigureVersionLoader(loader ToolVersionLoader) {
	r.versions = loader
}

// ConfigureSandbox 在平台启动时注入代码工具共用的 Runner。
func (r *Registry) ConfigureSandbox(runner SandboxRunner) {
	r.sandbox = runner
}

// RegisterSDK 在启动阶段注册内置 Go 执行器。
func (r *Registry) RegisterSDK(name string, executor Executor) {
	r.sdk[name] = executor
}

func (r *Registry) Build(target *tool.ExecutionConfig) (*BuiltTool, error) {
	if target == nil || target.Tool == nil || target.Config == nil {
		return nil, errors.New("tool execution config is required")
	}
	if target.Tool.Sensitive {
		return nil, ErrSensitiveToolRequiresApproval
	}

	cfg := target.Config
	inputSchema := cfg.Schema
	var executor Executor

	switch cfg.SourceType {
	case "rest_api":
		executor = NewRESTExecutor(r.client, cfg)

	case "mcp_server":
		// 使用当前工具版本的配置构建 MCP 执行器。
		mcp, err := newMCPExecutor(r.client, cfg)
		if err != nil {
			return nil, err
		}
		executor = mcp

	case "a2a":
		executor = newA2AExecutor(r.client, cfg)

	case "internal_sdk":
		name, _ := cfg.EndpointConfig["sdk_name"].(string)
		executor = r.sdk[name]
		if executor == nil {
			return nil, fmt.Errorf("internal_sdk %q is not registered", name)
		}

	case "code_execution":
		if r.sandbox == nil {
			return nil, errors.New("sandbox not configured")
		}

		// 语言取自工具版本配置。Final 在缺省时使用 Python。
		language, _ := cfg.EndpointConfig["language"].(string)
		if language == "" {
			language = "python"
		}
		executor = newSandboxExecutor(r.sandbox, language)

		// 整个平台的代码工具共用这份参数格式。
		inputSchema = map[string]any{
			"type": "object",
			"properties": map[string]any{
				"code": map[string]any{
					"type":        "string",
					"description": "要在沙箱里执行的代码",
				},
			},
			"required": []string{"code"},
		}

	default:
		return nil, fmt.Errorf("unsupported tool source: %s", cfg.SourceType)
	}

	validated, err := withSchemaValidation(executor, inputSchema)
	if err != nil {
		return nil, err
	}

	// 将执行时使用的参数格式一并返回，供 Eino 描述同一个工具。
	return &BuiltTool{
		ToolID:      target.Tool.ID,
		VersionID:   target.VersionID,
		Executor:    validated,
		InputSchema: inputSchema,
		KBScoped:    isKBScopedTool(cfg),
	}, nil
}

// 把工具版本的认证配置转换为http请求头
func authHeaders(auth map[string]any) map[string]string {
	headers := make(map[string]string)

	//支持单个认证请求头
	if key, _ := auth["header"].(string); key != "" {
		if value, ok := auth["value"].(string); ok {
			headers[http.CanonicalHeaderKey(key)] = value
		}
	}

	//同时支持多个请求头
	extra, _ := auth["headers"].(map[string]any)
	for key, raw := range extra {
		if value, ok := raw.(string); ok && key != "" {
			headers[http.CanonicalHeaderKey(key)] = value //http.CanonicalHeaderKey(key)规范化请求头名称
		}
	}
	return headers
}
