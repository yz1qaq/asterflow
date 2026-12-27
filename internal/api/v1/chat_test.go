package v1

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/yz1qaq/asterflow/internal/domain"
	"github.com/yz1qaq/asterflow/internal/runtime/engine"
)

type sseRecorder struct {
	*httptest.ResponseRecorder
	deadlines []time.Time
	flushErr  error
}

func (w *sseRecorder) SetWriteDeadline(deadline time.Time) error {
	w.deadlines = append(w.deadlines, deadline)
	return nil
}

func (w *sseRecorder) FlushError() error { return w.flushErr }

func TestSSEEmitterBoundsWriteAndReturnsFlushError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	recorder := &sseRecorder{ResponseRecorder: httptest.NewRecorder(), flushErr: context.DeadlineExceeded}
	c, _ := gin.CreateTestContext(recorder)
	emitter, err := newSSEEmitter(c.Writer)
	if err != nil {
		t.Fatal(err)
	}
	if err := emitter.Emit(ctx, engine.Event{Seq: 1, Type: engine.EventRunStarted}); !errors.Is(err, recorder.flushErr) {
		t.Fatalf("flush error = %v", err)
	}
	deadline, _ := ctx.Deadline()
	if len(recorder.deadlines) != 2 || !recorder.deadlines[0].Equal(deadline) || !recorder.deadlines[1].IsZero() {
		t.Fatalf("write deadlines = %v", recorder.deadlines)
	}
	if !c.Writer.Written() || recorder.Header().Get("Content-Type") != "text/event-stream" || recorder.Code != http.StatusOK {
		t.Fatalf("SSE response was not written through Gin: %+v", recorder.Result())
	}
}

func TestVisibleConversationMessages(t *testing.T) {
	if result := visibleConversationMessages(nil); result == nil || len(result) != 0 {
		t.Fatal("empty history must be an array")
	}
	key := "reused"
	skill := domain.ToolCall{ID: key, Name: "skill", Result: "internal"}
	order := domain.ToolCall{ID: "order", Name: "get_order"}
	business := domain.ToolCall{ID: "db-id", Name: "skill", ToolID: "registered", ProviderCallID: key}
	raw := []*domain.Message{
		{Role: "assistant", ToolCalls: []domain.ToolCall{skill, order}},
		{Role: "tool", ToolCallID: &key, Content: "internal"},
		{Role: "assistant", ToolCalls: []domain.ToolCall{skill}},
		{Role: "tool", ToolCallID: &key, Content: "error:skill unavailable"},
		{Role: "assistant", Content: "progress", ToolCalls: []domain.ToolCall{skill}},
		{Role: "tool", ToolCallID: &key, Content: "internal"},
		{Role: "assistant", ToolCalls: []domain.ToolCall{business}},
		{Role: "tool", ToolCallID: &key, Content: "business output"},
	}
	got := visibleConversationMessages(raw)
	if len(got) != 4 || len(got[0].ToolCalls) != 1 || got[0].ToolCalls[0].Name != order.Name ||
		got[1].Content != "progress" || len(got[1].ToolCalls) != 0 || len(got[2].ToolCalls) != 1 ||
		got[2].ToolCalls[0].ToolID != "registered" || got[3].Content != "business output" {
		t.Fatal("incorrect skill filtering or reused call ID")
	}
	if len(raw[0].ToolCalls) != 2 || raw[0].ToolCalls[0].Result != "internal" {
		t.Fatal("filter mutated the original messages")
	}

	// 历史里即使只有版本 ID，同名的业务工具仍要可见。
	business.ToolID, business.ToolVersionID = "", "version-only"
	history := []*domain.Message{
		{Role: "assistant", ToolCalls: []domain.ToolCall{business}},
		{Role: "tool", ToolCallID: &key, Content: "business output"},
	}
	if result := visibleConversationMessages(history); len(result) != 2 || len(result[0].ToolCalls) != 1 || result[1].Content != "business output" {
		t.Fatal("a skill-named tool with a version ID must stay visible")
	}
}
