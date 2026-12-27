# 摄取正文切分

学员新建 internal/platform/kb/chunk.go。保持 Final 按段落聚合和重叠窗口逻辑；长度与切片统一按 rune，修正多字节文本长度判断与切分不一致。 临时覆盖层已验证中文和混排、空白输入、段落换行、默认长度与非法重叠等 9 个样例。

```go
package kb

import "strings"

// chunkText 优先按段落分块。size 和 overlap 都以 rune 为单位。
func chunkText(text string, size, overlap int) []string {
	if size <= 0 {
		size = 500
	}
	if overlap < 0 || overlap >= size {
		overlap = size / 5
	}

	var chunks []string
	var current []rune
	for _, raw := range strings.Split(text, "\n\n") {
		paragraph := []rune(strings.TrimSpace(raw))
		if len(paragraph) == 0 {
			continue
		}

		// 加上换行和新段落会超长：先保存当前块，再保留尾部作重叠。
		if len(current) > 0 && len(current)+1+len(paragraph) > size {
			chunks = append(chunks, string(current))
			current = current[max(0, len(current)-overlap):]
		}
		if len(current) > 0 {
			current = append(current, '\n')
		}
		current = append(current, paragraph...)

		// 长段落按窗口切分，每次前进 size-overlap 个字符。
		for len(current) > size {
			chunks = append(chunks, string(current[:size]))
			current = current[size-overlap:]
		}
	}

	// 最后一个块即使没有填满，也要交给后续的向量化步骤。
	if len(current) > 0 {
		chunks = append(chunks, string(current))
	}
	return chunks
}
```
