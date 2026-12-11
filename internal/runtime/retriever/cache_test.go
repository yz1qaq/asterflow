package retriever

import (
	"context"
	"testing"
)

type countedEmbedder struct {
	Embedder
	batches [][]string
}

func (c *countedEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	c.batches = append(c.batches, texts)
	return c.Embedder.Embed(ctx, texts)
}
func TestEmbeddingCache(t *testing.T) {
	ctx := context.Background()
	inner := &countedEmbedder{Embedder: NewLocalEmbedder(16)}
	c := NewEmbeddingCache(inner)
	out, err := c.Embed(ctx, []string{"refund", "shipping", "refund"})
	if err != nil || len(out) != 3 || len(inner.batches) != 1 || len(inner.batches[0]) != 2 {
		t.Fatal(out, err, inner.batches)
	}
	out[0][0] = 9
	if out[2][0] == 9 {
		t.Fatal("shared result vector")
	}
	out, err = c.Embed(ctx, []string{"refund"})
	if err != nil || out[0][0] == 9 || len(inner.batches) != 1 {
		t.Fatal(err, inner.batches)
	}
}
