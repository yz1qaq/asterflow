# G08 代码工具版本装配

候选已通过 tooling 与 sandbox race，包括 Eino 参数、默认语言、缺少 Runner 和回环 HTTP 详细结果。HTTP 后端使用替身。正式 Go 待学员保存，服务启动注入与审计持久化待做。

新建 internal/runtime/sandbox/details.go。

```go
package sandbox

import (
    "context"

    "github.com/yz1qaq/asterflow/internal/runtime/tooling"
)

func (s *Sandbox) Run(ctx context.Context, language, code string) (string, error) {
    result, err := s.Execute(ctx, language, code)
    return result.Stdout, err
}

func (s *Sandbox) RunDetailed(ctx context.Context, language, code string) (tooling.SandboxResult, error) {
    result, err := s.Execute(ctx, language, code)
    return detailedResult(language, result), err
}

func (c *Client) RunDetailed(ctx context.Context, language, code string) (tooling.SandboxResult, error) {
    // 即使脚本失败，也将 Runner 已经返回的退出码和输出交给观察者。
    result, err := c.Execute(ctx, language, code)
    return detailedResult(language, result), err
}

func detailedResult(language string, result Result) tooling.SandboxResult {
    return tooling.SandboxResult{
        ExecutionID: result.ExecutionID, ContainerName: result.ContainerName,
        Language: language, Stdout: result.Stdout, Stderr: result.Stderr,
        ExitCode: result.ExitCode, DurationMS: result.DurationMS,
        TimedOut: result.TimedOut, OutputTruncated: result.OutputTruncated,
    }
}
```

internal/runtime/tooling/registry.go

```diff
--- internal/runtime/tooling/registry.go
+++ internal/runtime/tooling/registry.go
@@ -24,15 +24,17 @@
 }

 type BuiltTool struct {
-   ToolID    string
-   VersionID string
-   Executor  Executor
+   InputSchema map[string]any
+   ToolID      string
+   VersionID   string
+   Executor    Executor
 }

 type Registry struct {
    client   *http.Client
    sdk      map[string]Executor
    versions ToolVersionLoader
+   sandbox  SandboxRunner
 }

 func NewRegistry(policy *tool.EndpointPolicy) (*Registry, error) {
@@ -46,6 +48,11 @@
 // ConfigureVersionLoader 在启动时设置按版本读取配置的服务。
 func (r *Registry) ConfigureVersionLoader(loader ToolVersionLoader) {
    r.versions = loader
+}
+
+// ConfigureSandbox 在启动时注入代码工具共用的 Runner。
+func (r *Registry) ConfigureSandbox(runner SandboxRunner) {
+   r.sandbox = runner
 }

 // RegisterSDK 在启动阶段注册内置 Go 执行器。
@@ -62,6 +69,7 @@
    }

    cfg := target.Config
+   inputSchema := cfg.Schema
    var executor Executor

    // 工具的来源类型决定如何构造执行器。
@@ -74,14 +82,31 @@
        if executor == nil {
            return nil, fmt.Errorf("internal_sdk %q is not registered", name)
        }
+   case "code_execution":
+       if r.sandbox == nil {
+           return nil, errors.New("sandbox not configured")
+       }
+       language, _ := cfg.EndpointConfig["language"].(string)
+       if language == "" {
+           language = "python"
+       }
+       executor = newSandboxExecutor(r.sandbox, language)
+       // 代码工具的固定参数格式同时用于执行校验和模型声明。
+       inputSchema = map[string]any{
+           "type": "object",
+           "properties": map[string]any{
+               "code": map[string]any{"type": "string", "description": "要在沙箱里执行的代码"},
+           },
+           "required": []string{"code"},
+       }
    default:
        return nil, fmt.Errorf("unsupported tool source: %s", cfg.SourceType)
    }

-   validated, err := withSchemaValidation(executor, cfg.Schema)
+   validated, err := withSchemaValidation(executor, inputSchema)
    if err != nil {
        return nil, err
    }
    // 返回同一次读取拿到的版本 ID，调用方可以据此保存试跑记录。
-   return &BuiltTool{ToolID: target.Tool.ID, VersionID: target.VersionID, Executor: validated}, nil
+   return &BuiltTool{ToolID: target.Tool.ID, VersionID: target.VersionID, Executor: validated, InputSchema: inputSchema}, nil
 }
```

internal/runtime/tooling/eino.go

```diff
--- internal/runtime/tooling/eino.go
+++ internal/runtime/tooling/eino.go
@@ -40,9 +40,9 @@

    // 提供模型选择工具和生成参数时需要的描述。
    info := &schema.ToolInfo{Name: target.Tool.Name, Desc: target.Tool.Description}
-   if len(target.Config.Schema) > 0 {
+   if len(built.InputSchema) > 0 {
        // 保留 definitions 等原始关键字，使 Schema 内的引用仍可解析。
-       params := &jsonschema.Schema{Extras: maps.Clone(target.Config.Schema)}
+       params := &jsonschema.Schema{Extras: maps.Clone(built.InputSchema)}
        info.ParamsOneOf = schema.NewParamsOneOfByJSONSchema(params)
    }

```
