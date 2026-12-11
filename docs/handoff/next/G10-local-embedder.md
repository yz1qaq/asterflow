# 本地向量化

在 import 中加入 "hash/fnv" 和 "math"，保留原有接口和 tokenize，在文件末尾追加以下代码。 沿用 Final 的分词、FNV-1a、桶计数和 L2 归一化；先按无符号整数取模以避免有符号转换。 候选已在临时覆盖层验证四维示例、输入顺序、默认维度和零向量。

```go
type LocalEmbedder struct {
	dim int
}

var _ Embedder = (*LocalEmbedder)(nil)

func NewLocalEmbedder(dim int) *LocalEmbedder {
	if dim <= 0 {
		dim = 256
	}
	return &LocalEmbedder{dim: dim}
}

func (e *LocalEmbedder) Dim() int {
	return e.dim
}

func (e *LocalEmbedder) embedOne(text string) []float32 {
	vec := make([]float32, e.dim)
	for _, token := range tokenize(text) {
		// 每个词元单独计算哈希，相同词元总是落在同一个位置。
		h := fnv.New32a()
		_, _ = h.Write([]byte(token))
		index := uint64(h.Sum32()) % uint64(e.dim)
		vec[index]++
	}

	// L2 归一化：先计算向量长度，再用每个分量除以长度。
	var squaredLength float64
	for _, count := range vec {
		n := float64(count)
		squaredLength += n * n
	}
	length := math.Sqrt(squaredLength)
	if length > 0 {
		for i, count := range vec {
			vec[i] = float32(float64(count) / length)
		}
	}
	return vec
}

func (e *LocalEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	vectors := make([][]float32, len(texts))
	for i, text := range texts {
		// 与输入保持相同的下标，方便摄取流程将片段和向量配对。
		vectors[i] = e.embedOne(text)
	}
	return vectors, nil
}
```
