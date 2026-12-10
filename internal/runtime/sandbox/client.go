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

const maxResponseBytes = 8 << 20 // 8 MiB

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
			// Runner 地址由部署配置指定。遇到重定向，把响应交回 Execute 处理。
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (c *Client) Execute(ctx context.Context, language, code string) (Result, error) {
	body, err := json.Marshal(ExecuteRequest{
		Language: language,
		Code:     code,
	})
	if err != nil {
		return Result{}, err
	}

	// 把调用方的取消和超时传给本次 HTTP 请求。
	req, err := http.NewRequestWithContext(
		ctx, http.MethodPost, c.baseURL+executionsPath, bytes.NewReader(body),
	)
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

	// 例如令牌错误会收到 401，Runner 并发已满会收到 429。
	if resp.StatusCode != http.StatusOK {
		return Result{}, runnerHTTPError(resp)
	}

	// 多读一个字节，才能区分“刚好达到上限”和“响应超过上限”。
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

	// 脚本执行失败时，调用方仍然需要 stderr、退出码等诊断信息。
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
	return fmt.Errorf("sandbox runner returned %s: %s",
		resp.Status, strings.TrimSpace(string(message)))
}
