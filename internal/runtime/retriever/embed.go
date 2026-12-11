package retriever

import (
	"context"
	"hash/fnv"
	"math"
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
