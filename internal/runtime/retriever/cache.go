package retriever

import (
	"context"
	"errors"
	"slices"
	"sync"
)

// EmbeddingCache 是进程内缓存；一个实例只服务一种模型配置。
type EmbeddingCache struct {
	inner   Embedder
	mu      sync.Mutex
	vectors map[string][]float32
	keys    []string
	oldest  int
}

func NewEmbeddingCache(inner Embedder) *EmbeddingCache {
	return &EmbeddingCache{inner: inner, vectors: make(map[string][]float32)}
}
func (c *EmbeddingCache) Dim() int { return c.inner.Dim() }

func (c *EmbeddingCache) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := make([][]float32, len(texts))
	var missing []string
	positions := make(map[string][]int)
	c.mu.Lock()
	for i, text := range texts {
		if v, ok := c.vectors[text]; ok {
			out[i] = slices.Clone(v)
			continue
		}
		if len(positions[text]) == 0 {
			missing = append(missing, text)
		}
		positions[text] = append(positions[text], i)
	}
	c.mu.Unlock()
	if len(missing) == 0 {
		return out, nil
	}
	// 网络调用不持锁；只有整批有效才写入缓存。
	vs, err := c.inner.Embed(ctx, missing)
	if err != nil {
		return nil, err
	}
	if len(vs) != len(missing) {
		return nil, errors.New("embedding count mismatch")
	}
	for _, v := range vs {
		if len(v) != c.Dim() {
			return nil, errors.New("embedding dimension mismatch")
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	const capacity = 1024
	for j, text := range missing {
		if _, exists := c.vectors[text]; !exists {
			if len(c.keys) == capacity {
				delete(c.vectors, c.keys[c.oldest])
				c.keys[c.oldest] = text
				c.oldest = (c.oldest + 1) % capacity
			} else {
				c.keys = append(c.keys, text)
			}
			c.vectors[text] = slices.Clone(vs[j])
		}
		for _, i := range positions[text] {
			out[i] = slices.Clone(vs[j])
		}
	}
	return out, nil
}
