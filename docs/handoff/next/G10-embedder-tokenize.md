# 嵌入接口与本地分词

在 AsterFlow 创建 internal/runtime/retriever 目录，并在其中新建 embed.go。保持 Final 的本地分词规则：小写化、连续 ASCII 字母和数字成词、非 ASCII 字符逐个保留。下一次给本地实现接入哈希计数与归一化。 候选经临时副本测试通过。

```go
package retriever

import (
	"context"
	"strings"
)

// Embed 按输入顺序为每段文本返回一个向量；Dim 返回每个向量的维数。
type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
	Dim() int
}

// tokenize 为本地嵌入器拆词，重复出现的词要保留，供后续计数。
func tokenize(text string) []string {
	var tokens []string
	var word strings.Builder

	// 把已攒好的连续字母和数字作为一个词输出。
	flush := func() {
		if word.Len() > 0 {
			tokens = append(tokens, word.String())
			word.Reset()
		}
	}

	for _, r := range strings.ToLower(text) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			word.WriteRune(r)
		case r > 127:
			// 沿用 Final：每个非 ASCII 字符单独计入，包括中文标点。
			flush()
			tokens = append(tokens, string(r))
		default:
			// ASCII 空格、标点等起分隔作用。
			flush()
		}
	}
	flush()
	return tokens
}
```
