# G08 平台调用独立 Runner

新建 internal/runtime/sandbox/client.go。Client.Execute 组装执行请求并保留脚本失败的结果，Run 取 stdout，Check 调用就绪探针。沿用固定 Final 的协议与默认超时，固定端点拒绝跳转并限制响应大小。

```go
package sandbox

import (
    "bytes"
    "context"
    "encoding/json"
    "errors"
    "fmt"
    "io"
    "net/http"
    "net/url"
    "strings"
    "time"
)

const maxResponseBytes = 8 << 20

type Client struct {
    baseURL string
    token   string
    http    *http.Client
}

func NewClient(baseURL, token string) (*Client, error) {
    return NewClientWithTimeout(baseURL, token, 2*time.Minute)
}

func NewClientWithTimeout(baseURL, token string, timeout time.Duration) (*Client, error) {
    u, err := url.Parse(baseURL)
    if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
        u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(baseURL, "#") {
        return nil, errors.New("invalid sandbox runner URL")
    }
    if token == "" || timeout <= 0 {
        return nil, errors.New("sandbox runner requires a token and a positive timeout")
    }
    return &Client{
        baseURL: strings.TrimRight(u.String(), "/"),
        token:   token,
        http: &http.Client{
            Timeout: timeout,
            // 执行地址由部署指定，重定向直接交给调用方作为 HTTP 错误处理。
            CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
        },
    }, nil
}

func (c *Client) Execute(ctx context.Context, language, code string) (Result, error) {
    body, err := json.Marshal(ExecuteRequest{Language: language, Code: code})
    if err != nil {
        return Result{}, err
    }
    req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+executionsPath, bytes.NewReader(body))
    if err != nil {
        return Result{}, err
    }
    req.Header.Set("Content-Type", "application/json")
    req.Header.Set("Authorization", "Bearer "+c.token)

    resp, err := c.http.Do(req)
    if err != nil {
        return Result{}, fmt.Errorf("call sandbox runner: %w", err)
    }
    defer resp.Body.Close()
    if resp.StatusCode != http.StatusOK {
        return Result{}, runnerHTTPError(resp)
    }

    // 多读一个字节，区分刚好达到上限和超出上限。
    raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
    if err != nil {
        return Result{}, err
    }
    if len(raw) > maxResponseBytes {
        return Result{}, errors.New("sandbox runner response is too large")
    }
    var reply ExecuteResponse
    if err := json.Unmarshal(raw, &reply); err != nil {
        return Result{}, fmt.Errorf("decode sandbox runner response: %w", err)
    }
    // 脚本失败时仍然保留 stdout、stderr 和退出码。
    if reply.Error != "" {
        return reply.Result, errors.New(reply.Error)
    }
    return reply.Result, nil
}

func (c *Client) Run(ctx context.Context, language, code string) (string, error) {
    result, err := c.Execute(ctx, language, code)
    return result.Stdout, err
}

func (c *Client) Check(ctx context.Context) error {
    req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/readyz", nil)
    if err != nil {
        return err
    }
    resp, err := c.http.Do(req)
    if err != nil {
        return fmt.Errorf("sandbox runner readiness: %w", err)
    }
    defer resp.Body.Close()
    if resp.StatusCode != http.StatusOK {
        return runnerHTTPError(resp)
    }
    return nil
}

func runnerHTTPError(resp *http.Response) error {
    message, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
    return fmt.Errorf("sandbox runner returned %s: %s", resp.Status, strings.TrimSpace(string(message)))
}
```

候选通过 Go race、vet 与本机回环 HTTP 到真实 Docker 的计算验证。正式 Go 待负责人保存。
