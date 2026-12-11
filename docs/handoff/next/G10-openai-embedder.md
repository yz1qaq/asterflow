# Eino OpenAI 嵌入器

新建文件写入完整代码；go.mod 将已有 ACL v0.1.17 标为直接依赖，版本不变。 候选在临时覆盖层使用真实 Eino 客户端和本地 HTTP 测试服务验证请求、正常响应和两个形状错误；未调用供应商。

```go
package retriever

import (
	"context"
	"fmt"
	"net/http"
	"time"

	aclopenai "github.com/cloudwego/eino-ext/libs/acl/openai"
)

type OpenAIEmbedder struct {
	client *aclopenai.EmbeddingClient
	dim    int
}

var _ Embedder = (*OpenAIEmbedder)(nil)

func (e *OpenAIEmbedder) Dim() int {
	return e.dim
}

func (e *OpenAIEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	// 一次提交整批片段，请求的取消信号也传给 Eino。
	embeddings, err := e.client.EmbedStrings(ctx, texts)
	if err != nil {
		return nil, fmt.Errorf("embeddings request: %w", err)
	}
	if len(embeddings) != len(texts) {
		return nil, fmt.Errorf("expected %d embeddings, got %d", len(texts), len(embeddings))
	}

	vectors := make([][]float32, len(embeddings))
	for i, embedding := range embeddings {
		// 数量正确后，再检查每条向量的维数，并转换成项目使用的 float32。
		if len(embedding) != e.dim {
			return nil, fmt.Errorf("embedding %d: expected dimension %d, got %d", i, e.dim, len(embedding))
		}
		vectors[i] = make([]float32, len(embedding))
		for j, value := range embedding {
			vectors[i][j] = float32(value)
		}
	}
	return vectors, nil
}

func NewEmbedder(kind string, dim int, baseURL, apiKey, model string) (Embedder, error) {
	switch kind {
	case "", "local":
		return NewLocalEmbedder(dim), nil
	case "openai":
		if baseURL == "" || apiKey == "" {
			return nil, fmt.Errorf("openai embedder requires a base URL and API key")
		}
		// 此处仅创建客户端；真正的网络请求发生在 Embed 中。
		client, err := aclopenai.NewEmbeddingClient(context.Background(), &aclopenai.EmbeddingConfig{
			BaseURL:    baseURL,
			APIKey:     apiKey,
			Model:      model,
			HTTPClient: &http.Client{Timeout: 30 * time.Second},
		})
		if err != nil {
			return nil, fmt.Errorf("create Eino OpenAI embedder: %w", err)
		}
		return &OpenAIEmbedder{client: client, dim: dim}, nil
	default:
		return nil, fmt.Errorf("unknown embedder kind %q", kind)
	}
}
```
