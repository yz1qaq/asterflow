package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/adk"
	einotool "github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/yz1qaq/asterflow/internal/domain"
	"github.com/yz1qaq/asterflow/internal/platform/tool"
	"github.com/yz1qaq/asterflow/internal/runtime/llm"
	"github.com/yz1qaq/asterflow/internal/runtime/skillrunner"
	"github.com/yz1qaq/asterflow/internal/runtime/tooling"
)

type streamingGateway struct {
	llm.Gateway
	stream llm.Stream
}

func (g streamingGateway) Stream(context.Context, string, string, llm.GenerateRequest) (llm.Stream, error) {
	return g.stream, nil
}

type cancellableModelStream struct {
	started bool
	closed  chan struct{}
}

func (s *cancellableModelStream) Recv(ctx context.Context) (*llm.StreamChunk, error) {
	if !s.started {
		s.started = true
		return &llm.StreamChunk{Content: "partial"}, nil
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func (s *cancellableModelStream) Close() error {
	close(s.closed)
	return nil
}

type captureEvent func(context.Context, Event) error

func (f captureEvent) Emit(ctx context.Context, ev Event) error {
	return f(ctx, ev)
}

func TestADKTurnCancellationClosesGatewayStream(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	stream := &cancellableModelStream{closed: make(chan struct{})}
	executor := NewExecutor(nil, streamingGateway{stream: stream})
	sawDelta := false
	_, err := executor.Run(ctx, RunInput{
		ConversationID: "conversation", AgentVersionID: "v1", TurnRevision: 4,
		RuntimeConfigJSON: `{}`, UserInput: "hello",
	}, captureEvent(func(_ context.Context, event Event) error {
		if event.Type == EventModelDelta {
			sawDelta = true
			cancel()
		}
		return nil
	}))
	if !sawDelta || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled run: saw delta = %t, err = %v", sawDelta, err)
	}
	select {
	case <-stream.closed:
	case <-time.After(time.Second):
		t.Fatal("ADK did not release the Gateway stream")
	}
}

type fixtureToolBuilder func(context.Context, string, string) (einotool.InvokableTool, domain.ToolIdentity, error)

func (f fixtureToolBuilder) BuildByVersion(ctx context.Context, workspaceID, versionID string) (einotool.InvokableTool, domain.ToolIdentity, error) {
	return f(ctx, workspaceID, versionID)
}

type fixtureInvokable struct{ name, value string }

func (t fixtureInvokable) Info(context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{Name: t.name}, nil
}

func (t fixtureInvokable) InvokableRun(context.Context, string, ...einotool.Option) (string, error) {
	return t.value, nil
}

func TestBuildToolsFromSnapshot(t *testing.T) {
	ctx := context.Background()
	executor := NewExecutor(nil, nil)
	if tools, _, err := executor.buildTools(ctx, RunInput{}); err != nil || len(tools) != 0 {
		t.Fatalf("empty tool list: %v, %v", tools, err)
	}
	in := RunInput{WorkspaceID: "orders-space", ToolVersionIDs: []string{"order-v1", "inventory-v3"}}
	if _, _, err := executor.buildTools(ctx, in); err == nil {
		t.Fatal("accepts requested tool versions without a builder")
	}
	unknown := errors.New("fixture version does not exist")
	names := map[string]string{"order-v1": "get_order", "order-v2": "get_order", "inventory-v3": "get_inventory"}
	executor.ConfigureTools(fixtureToolBuilder(func(_ context.Context, space, id string) (einotool.InvokableTool, domain.ToolIdentity, error) {
		if space != in.WorkspaceID {
			t.Fatalf("wrong tool lookup workspace: %s", space)
		}
		name := names[id]
		if name == "" {
			return nil, domain.ToolIdentity{}, unknown
		}
		return fixtureInvokable{name: name, value: id}, domain.ToolIdentity{ToolID: name + "-tool", VersionID: id}, nil
	}))
	tools, identities, err := executor.buildTools(ctx, in)
	if err != nil || len(tools) != 2 {
		t.Fatalf("build tools: %v, %v", tools, err)
	}
	wantOrder := domain.ToolIdentity{ToolID: "get_order-tool", VersionID: "order-v1"}
	wantInventory := domain.ToolIdentity{ToolID: "get_inventory-tool", VersionID: "inventory-v3"}
	if identities["get_order"] != wantOrder || identities["get_inventory"] != wantInventory {
		t.Fatalf("wrong tool identities: %v", identities)
	}
	node, err := compose.NewToolNode(ctx, &compose.ToolsNodeConfig{Tools: tools, ExecuteSequentially: true})
	if err != nil {
		t.Fatal(err)
	}
	result, err := node.Invoke(ctx, schema.AssistantMessage("", []schema.ToolCall{{
		ID: "call-1", Type: "function",
		Function: schema.FunctionCall{Name: "get_order", Arguments: "{}"},
	}}))
	if err != nil || len(result) != 1 || result[0].Content != "order-v1" {
		t.Fatalf("wrong snapshot tool executed: %+v (%v)", result, err)
	}
	in.ToolVersionIDs = []string{"order-v1", "order-v2"}
	if _, _, err := executor.buildTools(ctx, in); err == nil || !strings.Contains(err.Error(), "duplicate tool name") {
		t.Fatalf("ambiguous model-facing tool names were accepted: %v", err)
	}
	in.ToolVersionIDs = []string{"missing"}
	if _, _, err := executor.buildTools(ctx, in); !errors.Is(err, unknown) {
		t.Fatalf("original build error was not preserved: %v", err)
	}
}

type scriptedToolGateway struct {
	llm.Gateway
	requests []llm.GenerateRequest
}

func (g *scriptedToolGateway) Stream(ctx context.Context, space, classification string, req llm.GenerateRequest) (llm.Stream, error) {
	g.requests = append(g.requests, req)
	index := 0
	if len(g.requests) == 1 {
		return &toolFixtureStream{chunks: []llm.StreamChunk{
			{Content: "pre-tool narration"},
			{ToolCalls: []llm.ToolCall{{
				Index: &index, ID: "call-order", Type: "function",
				Function: schema.FunctionCall{Name: "get_order", Arguments: "{"},
			}}},
			{ToolCalls: []llm.ToolCall{{Index: &index, Function: schema.FunctionCall{Arguments: "}"}}}},
			{Done: true, Model: "first", Usage: llm.Usage{PromptTokens: 4, CompletionTokens: 2, TotalTokens: 6}},
		}}, nil
	}
	if len(g.requests) != 2 {
		return nil, errors.New("unexpected number of model calls")
	}
	return &toolFixtureStream{chunks: []llm.StreamChunk{
		{Content: "等待"},
		{Content: "发货"},
		{Done: true, Model: "last", Usage: llm.Usage{PromptTokens: 6, CompletionTokens: 3, TotalTokens: 9}},
	}}, nil
}

type toolFixtureStream struct {
	chunks []llm.StreamChunk
}

func (s *toolFixtureStream) Recv(ctx context.Context) (*llm.StreamChunk, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(s.chunks) == 0 {
		return nil, io.EOF
	}
	chunk := s.chunks[0]
	s.chunks = s.chunks[1:]
	return &chunk, nil
}

func (s *toolFixtureStream) Close() error { return nil }

func TestADKInvokesPinnedToolAndFeedsResultBack(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	gateway := &scriptedToolGateway{}
	executor := NewExecutor(nil, gateway)
	executor.ConfigureTools(fixtureToolBuilder(func(_ context.Context, space, version string) (einotool.InvokableTool, domain.ToolIdentity, error) {
		if space != "tenant-one" || version != "order-version-one" {
			t.Fatalf("tool resolution: %s, %s", space, version)
		}
		return fixtureInvokable{name: "get_order", value: "awaiting_shipment"}, domain.ToolIdentity{ToolID: "order-tool", VersionID: version}, nil
	}))
	var emitted []string
	var events []Event
	result, err := executor.Run(ctx, RunInput{
		WorkspaceID: "tenant-one", RuntimeConfigJSON: "{\"system_prompt\":\"customer support\"}",
		ToolVersionIDs: []string{"order-version-one"}, UserInput: "When will it ship?",
	}, captureEvent(func(_ context.Context, event Event) error {
		events = append(events, event)
		if event.Type == EventModelDelta {
			var delta ModelDelta
			if err := json.Unmarshal(event.Data, &delta); err != nil {
				return err
			}
			emitted = append(emitted, delta.Content)
		}
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if result.Content != "等待发货" || strings.Join(emitted, "") != result.Content || result.Model != "last" ||
		result.Usage != (llm.Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15}) {
		t.Fatalf("result = %+v, emitted = %v", result, emitted)
	}
	if len(gateway.requests) != 2 {
		t.Fatalf("got %d calls to the model", len(gateway.requests))
	}
	if len(events) != 5 || events[2].Type != EventToolCall || events[3].Type != EventToolResult ||
		events[2].Seq+1 != events[3].Seq || events[4].Type != EventModelDelta {
		t.Fatalf("unexpected tool event order: %+v", events)
	}
	var started ToolCallEvent
	var finished ToolResultEvent
	if err := json.Unmarshal(events[2].Data, &started); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(events[3].Data, &finished); err != nil {
		t.Fatal(err)
	}
	if started.CallID != "call-order" || started.CallID != finished.CallID ||
		started.Arguments != "{}" || finished.Status != "success" || finished.Output != "awaiting_shipment" {
		t.Fatalf("tool event payload: %+v %+v", started, finished)
	}
	first, second := gateway.requests[0], gateway.requests[1]
	if len(first.Tools) != 1 || first.Tools[0].Name != "get_order" || first.SystemPrompt != "customer support" {
		t.Fatalf("model did not receive the pinned tool: %+v", first)
	}
	if len(second.Messages) != 3 {
		t.Fatalf("unexpected second request messages: %+v", second.Messages)
	}
	call, tool := second.Messages[1], second.Messages[2]
	if call.Role != "assistant" || len(call.ToolCalls) != 1 || call.ToolCalls[0].Function.Arguments != "{}" ||
		tool.Role != "tool" || tool.Content != "awaiting_shipment" || tool.ToolCallID != call.ToolCalls[0].ID {
		t.Fatalf("tool output was not paired with the model call: %+v %+v", call, tool)
	}
}

func TestToolEventMiddlewareReportsRecoverableFailure(t *testing.T) {
	var types []EventType
	var reported ToolResultEvent
	middleware := toolEventMiddleware(func(kind EventType, data any) error {
		types = append(types, kind)
		if kind == EventToolResult {
			reported = data.(ToolResultEvent)
		}
		return nil
	}, &toolBatchGuard{})
	result, err := middleware.Invokable(func(context.Context, *compose.ToolInput) (*compose.ToolOutput, error) {
		if len(types) != 1 || types[0] != EventToolCall {
			t.Fatalf("call event missing before execution: %v", types)
		}
		return nil, errors.New("fixture error with internal metadata")
	})(context.Background(), &compose.ToolInput{Name: "get_order", CallID: "failed-call", Arguments: "{}"})
	if err != nil || result.Result != "error: tool execution failed" {
		t.Fatalf("tool failure should return a model-visible result: %v %v", result, err)
	}
	if len(types) != 2 || types[1] != EventToolResult || reported.CallID != "failed-call" ||
		reported.Status != "error" || reported.Error != "工具执行失败" || reported.Output != "" {
		t.Fatalf("tool failure event: %v %+v", types, reported)
	}
}

func TestToolHistoryRetainsCallAndResultAtWindowBoundary(t *testing.T) {
	callID := "provider_1"
	history := []*domain.Message{
		{Role: "user", Content: "查订单"},
		{Role: "assistant", ToolCalls: []domain.ToolCall{{ID: "database-id", ProviderCallID: callID, Name: "get_order", Args: "not-json"}}},
		{Role: "tool", ToolCallID: &callID, Content: "工具失败"},
		{Role: "assistant", Content: "请提供订单号"},
	}
	for range 4 {
		history = append(history, &domain.Message{Role: "user", Content: "你好"}, &domain.Message{Role: "assistant", Content: "你好"})
	}
	got, err := buildModelMessages(history, "继续")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 13 || len(got[1].ToolCalls) != 1 || got[1].ToolCalls[0].ID != callID ||
		got[1].ToolCalls[0].Function.Arguments != "{}" || got[2].ToolCallID != callID {
		t.Fatalf("tool pair broken at boundary: %+v", got)
	}
}

func TestADKReportsUnknownToolAndFeedsFailureBack(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	gateway := &scriptedToolGateway{}
	executor := NewExecutor(nil, gateway)
	executor.ConfigureTools(fixtureToolBuilder(func(_ context.Context, _, version string) (einotool.InvokableTool, domain.ToolIdentity, error) {
		return fixtureInvokable{name: "get_inventory", value: "unused"}, domain.ToolIdentity{ToolID: "inventory-tool", VersionID: version}, nil
	}))

	var events []Event
	result, err := executor.Run(ctx, RunInput{
		WorkspaceID: "tenant-one", RuntimeConfigJSON: "{}",
		ToolVersionIDs: []string{"inventory-v1"}, UserInput: "When will it ship?",
	}, captureEvent(func(_ context.Context, event Event) error {
		events = append(events, event)
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 5 || events[2].Type != EventToolCall || events[3].Type != EventToolResult ||
		events[2].Seq+1 != events[3].Seq || events[4].Type != EventModelDelta {
		t.Fatalf("unknown tool did not emit an ordered call/result pair: %+v", events)
	}
	var launched ToolCallEvent
	if err := json.Unmarshal(events[2].Data, &launched); err != nil {
		t.Fatal(err)
	}
	var failed ToolResultEvent
	if err := json.Unmarshal(events[3].Data, &failed); err != nil {
		t.Fatal(err)
	}
	if launched.CallID != "call-order" || launched.Name != "get_order" || launched.Arguments != "{}" ||
		failed.CallID != launched.CallID || failed.Name != launched.Name || failed.Status != "error" || failed.Error == "" {
		t.Fatalf("unexpected failure events: %+v %+v", launched, failed)
	}
	if len(result.ToolResults) != 1 || result.ToolResults[0] != failed {
		t.Fatalf("tool result for storage differs from the SSE failure: %+v", result.ToolResults)
	}
	if len(gateway.requests) != 2 || len(result.ToolMessages) != 2 {
		t.Fatalf("missing model retry or tool transcript: %d %+v", len(gateway.requests), result.ToolMessages)
	}
	tool := gateway.requests[1].Messages[len(gateway.requests[1].Messages)-1]
	if tool.Role != "tool" || tool.ToolCallID != launched.CallID ||
		tool.Content != `error: tool "get_order" is not available` ||
		result.ToolMessages[1].ToolCallID != launched.CallID || result.ToolMessages[1].Content != tool.Content {
		t.Fatalf("model and stored transcript must receive fallback result: %+v %+v", tool, result.ToolMessages)
	}
}

func TestKBToolPolicy(t *testing.T) {
	tools := map[string]domain.ToolIdentity{
		"refund_lookup": {KBScoped: true},
		"get_order":     {},
	}
	policy := newKBToolPolicy(tools, []string{"kb-refund"})
	for _, args := range []string{`{}`, `{"kb_id":3}`, `{`} {
		if err := policy.checkCall("refund_lookup", args); err == nil {
			t.Errorf("accepted invalid kb_id in %q", args)
		}
	}
	empty := newKBToolPolicy(tools, nil)
	if err := empty.checkCall("refund_lookup", `{"kb_id":"kb-refund"}`); err == nil {
		t.Error("accepted a KB call with empty scope")
	}
	if err := empty.checkCall("get_order", `{"order_id":"A100"}`); err != nil {
		t.Fatalf("ordinary tool rejected by KB check: %v", err)
	}

	// 同名工具的两次调用通过各自的调用 ID 区分。
	calls := []schema.ToolCall{
		{ID: "first", Function: schema.FunctionCall{Name: "refund_lookup", Arguments: `{"kb_id":"kb-refund"}`}},
		{ID: "second", Function: schema.FunctionCall{Name: "refund_lookup", Arguments: `{"kb_id":"kb-refund"}`}},
		{ID: "order", Function: schema.FunctionCall{Name: "get_order", Arguments: `{"order_id":"A100"}`}},
	}
	if denied := policy.deniedCalls(calls); len(denied) != 0 {
		t.Fatalf("allowed batch rejected: %v", denied)
	}
	calls[1].Function.Arguments = `{"kb_id":"kb-stock"}`
	denied := policy.deniedCalls(calls)
	const batchReason = "error: tool call batch rejected because another call violated policy"
	if len(denied) != len(calls) || denied["first"] != batchReason || denied["order"] != batchReason ||
		denied["second"] != `error: knowledge base "kb-stock" is not attached to the agent` {
		t.Fatalf("unexpected denial reasons by call ID: %v", denied)
	}
}

type batchTestGateway struct {
	llm.Gateway
	requests []llm.GenerateRequest
}

func (g *batchTestGateway) Stream(_ context.Context, _, _ string, req llm.GenerateRequest) (llm.Stream, error) {
	g.requests = append(g.requests, req)
	done := llm.StreamChunk{Done: true, Model: "fixture"}
	first, second, third := 0, 1, 2
	switch len(g.requests) {
	case 1:
		// 最后一个调用的参数分两段返回，在读完整条调用前不能执行第一个工具。
		return &toolFixtureStream{chunks: []llm.StreamChunk{
			{ToolCalls: []llm.ToolCall{
				{Index: &first, ID: "call-order", Type: "function", Function: schema.FunctionCall{Name: "get_order", Arguments: "{}"}},
				{Index: &second, ID: "call-unknown", Type: "function", Function: schema.FunctionCall{Name: "unavailable", Arguments: "{}"}},
				{Index: &third, ID: "call-kb", Type: "function", Function: schema.FunctionCall{Name: "refund_lookup", Arguments: `{"kb_id":`}},
			}},
			{ToolCalls: []llm.ToolCall{{Index: &third, Function: schema.FunctionCall{Arguments: `"kb-stock"}`}}}},
			done,
		}}, nil
	case 2:
		return &toolFixtureStream{chunks: []llm.StreamChunk{
			{ToolCalls: []llm.ToolCall{{Index: &first, ID: "call-retry", Type: "function", Function: schema.FunctionCall{Name: "refund_lookup", Arguments: `{"kb_id":"kb-refund"}`}}}},
			done,
		}}, nil
	case 3:
		return &toolFixtureStream{chunks: []llm.StreamChunk{{Content: "done"}, done}}, nil
	default:
		return nil, errors.New("unexpected model call")
	}
}

type recordingBatchTool struct {
	fixtureInvokable
	executions *[]string
}

func (tool recordingBatchTool) InvokableRun(_ context.Context, args string, _ ...einotool.Option) (string, error) {
	*tool.executions = append(*tool.executions, tool.name+" "+args)
	return "passage", nil
}

func TestADKRejectsWholeKBBatchBeforeExecution(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	gateway := &batchTestGateway{}
	executor := NewExecutor(nil, gateway)
	var executions []string
	executor.ConfigureTools(fixtureToolBuilder(func(_ context.Context, _, name string) (einotool.InvokableTool, domain.ToolIdentity, error) {
		return recordingBatchTool{fixtureInvokable{name: name}, &executions}, domain.ToolIdentity{KBScoped: name == "refund_lookup"}, nil
	}))
	result, err := executor.Run(ctx, RunInput{
		WorkspaceID: "space", RuntimeConfigJSON: "{}", UserInput: "refund",
		KBIDs: []string{"kb-refund"}, ToolVersionIDs: []string{"get_order", "refund_lookup"},
	}, captureEvent(func(context.Context, Event) error { return nil }))
	if err != nil {
		t.Fatal(err)
	}
	if len(executions) != 1 || executions[0] != `refund_lookup {"kb_id":"kb-refund"}` {
		t.Fatalf("unexpected executions across denied and allowed batches: %v", executions)
	}
	const batchReason = "error: tool call batch rejected because another call violated policy"
	expected := map[string]string{
		"call-order": batchReason, "call-unknown": batchReason,
		"call-kb": `error: knowledge base "kb-stock" is not attached to the agent`,
	}
	if len(gateway.requests) != 3 || len(result.ToolResults) != 4 {
		t.Fatalf("model requests=%d tool outcomes=%v", len(gateway.requests), result.ToolResults)
	}
	for id, reason := range expected {
		var model, stored, event int
		for _, msg := range gateway.requests[1].Messages {
			if msg.Role == "tool" && msg.ToolCallID == id && msg.Content == reason {
				model++
			}
		}
		for _, msg := range result.ToolMessages {
			if msg.Role == schema.Tool && msg.ToolCallID == id && msg.Content == reason {
				stored++
			}
		}
		for _, outcome := range result.ToolResults {
			if outcome.CallID == id && outcome.Status == "error" && outcome.Error == reason {
				event++
			}
		}
		if model != 1 || stored != 1 || event != 1 {
			t.Errorf("%s rejection count: model=%d history=%d events=%d", id, model, stored, event)
		}
	}
}

func TestKnowledgeBaseToolInfoIsPerRun(t *testing.T) {
	info := &schema.ToolInfo{Name: "refund_lookup", ParamsOneOf: schema.NewParamsOneOfByJSONSchema(&jsonschema.Schema{Extras: map[string]any{
		"type": "object", "properties": map[string]any{"kb_id": map[string]any{"type": "string"}},
		"x-limit": json.Number("9007199254740993"),
	}})}
	original := fixtureInvokable{name: "refund_lookup", value: "passage"}
	for _, id := range []string{"refund", "shipping"} {
		scoped, err := scopeKnowledgeBaseTool(original, info, []string{id})
		if err != nil {
			t.Fatal(err)
		}
		got, err := scoped.Info(context.Background())
		if err != nil || got == info {
			t.Fatalf("shared ToolInfo: %v", err)
		}
		params, err := got.ParamsOneOf.ToJSONSchema()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(params)
		if err != nil || !strings.Contains(string(raw), `"enum":["`+id+`"]`) || !strings.Contains(string(raw), `"default":"`+id+`"`) || !strings.Contains(string(raw), `"x-limit":9007199254740993`) {
			t.Fatalf("scoped schema: %s %v", raw, err)
		}
		out, err := scoped.InvokableRun(context.Background(), `{}`)
		if err != nil || out != "passage" {
			t.Fatalf("original executor: %s %v", out, err)
		}
	}
	params, err := info.ParamsOneOf.ToJSONSchema()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(params)
	if err != nil || strings.Contains(string(raw), `"enum"`) {
		t.Fatalf("changed original schema: %s %v", raw, err)
	}
}

func TestSkillBackendForTurn(t *testing.T) {
	auto := skillrunner.Spec{Name: "logistics", Description: "track orders"}
	manual := skillrunner.Spec{Name: "refund", DisableModelInvocation: true, Body: "refund v1"}
	other := skillrunner.Spec{Name: "review", DisableModelInvocation: true}
	specs := []skillrunner.Spec{manual, auto, other}
	history := []*domain.Message{
		{Role: "user", Content: "/refund order 123"},
		{Role: "assistant", Content: "done"},
	}
	for _, tc := range []struct {
		input, wantName string
		wantList        []string
	}{
		{"/refund order 123", "refund", []string{"logistics", "refund"}},
		{"/skill refund order 123", "refund", []string{"logistics", "refund"}},
		{"track order 123", "", []string{"logistics"}},
		{"/logistics", "logistics", []string{"logistics"}},
		{"/unknown", "", []string{"logistics"}},
	} {
		messages, err := buildModelMessages(history, tc.input)
		if err != nil {
			t.Fatal(err)
		}
		messages = append(messages, nil, schema.AssistantMessage("/review", nil), schema.ToolMessage("/review", "t"))
		name, backend := skillBackendForTurn(messages, specs)
		if name != tc.wantName || backend == nil {
			t.Fatalf("input %q: explicit %q, backend nil %t", tc.input, name, backend == nil)
		}
		list, err := backend.List(t.Context())
		if err != nil || len(list) != len(tc.wantList) {
			t.Fatalf("input %q: list %+v, err %v", tc.input, list, err)
		}
		for i, want := range tc.wantList {
			if list[i].Name != want {
				t.Fatalf("input %q: unexpected list %+v", tc.input, list)
			}
		}
		if _, err := backend.Get(t.Context(), "review"); err == nil {
			t.Fatal("unselected manual skill visible")
		}
		got, err := backend.Get(t.Context(), "refund")
		if tc.wantName == "refund" {
			if err != nil || got.Content != manual.Body {
				t.Fatalf("manual skill %+v: %v", got, err)
			}
		} else if err == nil {
			t.Fatalf("input %q: manual skill leaked", tc.input)
		}
	}
	if name, backend := skillBackendForTurn(nil, []skillrunner.Spec{manual}); name != "" || backend != nil {
		t.Fatal("empty catalog should skip middleware")
	}
	if name, backend := skillBackendForTurn([]*schema.Message{schema.UserMessage("/refund")}, nil); name != "" || backend != nil {
		t.Fatal("unexpected backend for an empty snapshot")
	}
	if !specs[0].DisableModelInvocation || specs[0].Name != "refund" {
		t.Fatal("snapshot mutated")
	}
}

type skillTestGateway struct {
	llm.Gateway
	skill    string
	requests []llm.GenerateRequest
}

func (g *skillTestGateway) Stream(_ context.Context, _, _ string, req llm.GenerateRequest) (llm.Stream, error) {
	g.requests = append(g.requests, req)
	done := llm.StreamChunk{Done: true, Model: "fixture"}
	switch len(g.requests) {
	case 1:
		index := 0
		args, _ := json.Marshal(map[string]string{"skill": g.skill})
		return &toolFixtureStream{chunks: []llm.StreamChunk{
			{Content: "before skill"},
			{ToolCalls: []llm.ToolCall{{Index: &index, ID: "call-skill", Type: "function",
				Function: schema.FunctionCall{Name: "skill", Arguments: string(args)}}}},
			done,
		}}, nil
	case 2:
		return &toolFixtureStream{chunks: []llm.StreamChunk{{Content: "received"}, done}}, nil
	default:
		return nil, errors.New("unexpected extra skill call")
	}
}

func TestADKSkillMiddleware(t *testing.T) {
	for _, tc := range []struct {
		name, input, requested               string
		explicit, network, allowed, wantBody bool
	}{
		{"manual only", "/refund order", "refund", true, false, false, true},
		{"automatic", "refund order", "refund", false, false, false, true},
		{"network allowed", "refund order", "refund", false, true, true, true},
		{"network denied", "refund order", "refund", false, true, false, false},
		{"hidden skill", "refund order", "private", false, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			gw := &skillTestGateway{skill: tc.requested}
			in := RunInput{RuntimeConfigJSON: "{}", UserInput: tc.input, AllowNetwork: tc.allowed, Skills: []skillrunner.Spec{
				{Name: "refund", Description: "handle orders", Body: "refund-v1-body", DisableModelInvocation: tc.explicit, RequiresNetwork: tc.network},
				{Name: "private", Description: "internal-review", Body: "private-v1-body", DisableModelInvocation: true},
			}}
			var triggers int
			var deltas string
			result, err := NewExecutor(nil, gw).Run(ctx, in, captureEvent(func(_ context.Context, e Event) error {
				if strings.Contains(string(e.Data), "-v1-body") {
					return errors.New("skill body leaked in event")
				}
				switch e.Type {
				case "skill_trigger":
					var data struct{ Name string }
					if err := json.Unmarshal(e.Data, &data); err != nil || data.Name != "refund" {
						return errors.New("wrong trigger name")
					}
					triggers++
				case EventToolCall, EventToolResult:
					return errors.New("skill reported as business tool")
				case EventModelDelta:
					var delta ModelDelta
					if err := json.Unmarshal(e.Data, &delta); err != nil {
						return err
					}
					deltas += delta.Content
				}
				return nil
			}))
			if err != nil {
				t.Fatal(err)
			}
			if len(gw.requests) != 2 || result.Content != "received" || deltas != "received" {
				t.Fatalf("requests=%d, answer=%q, deltas=%q", len(gw.requests), result.Content, deltas)
			}
			first, second := gw.requests[0], gw.requests[1]
			if len(first.Tools) != 1 || first.Tools[0].Name != "skill" || !strings.Contains(first.Tools[0].Desc, "handle orders") || strings.Contains(first.Tools[0].Desc, "internal-review") || strings.Contains(first.Tools[0].Desc+first.SystemPrompt, "-v1-body") {
				t.Fatal("unexpected first skill catalog")
			}
			if strings.Contains(first.SystemPrompt, "用户已显式选择") != tc.explicit {
				t.Fatal("unexpected selection instruction")
			}
			if len(second.Messages) < 3 || len(result.ToolMessages) != 2 {
				t.Fatalf("history=%d stored=%d", len(second.Messages), len(result.ToolMessages))
			}
			last := second.Messages[len(second.Messages)-1]
			if last.Role != "tool" || last.ToolCallID != "call-skill" || last.Content == "" || strings.Contains(last.Content, "private-v1-body") || result.ToolMessages[0].Role != schema.Assistant || result.ToolMessages[1].ToolCallID != last.ToolCallID || result.ToolMessages[1].Content != last.Content {
				t.Fatalf("bad tool message %+v", last)
			}
			if tc.wantBody {
				if triggers != 1 || last.Content != skillrunner.L2Message(in.Skills[0]) {
					t.Fatalf("trigger=%d body=%q", triggers, last.Content)
				}
			} else if triggers != 0 || strings.Contains(last.Content, "refund-v1-body") {
				t.Fatal("blocked skill triggered")
			}
		})
	}
}

func TestADKSkillsAndBusinessTools(t *testing.T) {
	for _, name := range []string{"get_order", "skill"} {
		t.Run(name, func(t *testing.T) {
			gw := &scriptedToolGateway{}
			executor := NewExecutor(nil, gw)
			executor.ConfigureTools(fixtureToolBuilder(func(_ context.Context, _, id string) (einotool.InvokableTool, domain.ToolIdentity, error) {
				return fixtureInvokable{name: name, value: "ordered"}, domain.ToolIdentity{ToolID: "order", VersionID: id}, nil
			}))
			in := RunInput{RuntimeConfigJSON: "{}", UserInput: "order", ToolVersionIDs: []string{"order-v1"}, Skills: []skillrunner.Spec{{Name: "refund", Body: "private-v1-body"}}}
			result, err := executor.Run(t.Context(), in, captureEvent(func(_ context.Context, e Event) error { return nil }))
			if name == "skill" {
				if err == nil || !strings.Contains(err.Error(), "duplicate tool name") || len(gw.requests) > 0 {
					t.Fatalf("name collision should stop before model: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(gw.requests) != 2 || len(gw.requests[0].Tools) != 2 || len(result.ToolResults) != 1 || result.ToolResults[0].Output != "ordered" {
				t.Fatalf("ordinary tool call failed: %+v", result)
			}
		})
	}
}

// 从默认注册表读取指标。只比较单次执行的增量，避免依赖进程初值。
func skillTriggerCount(t *testing.T) float64 {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, family := range families {
		if family.GetName() != "asterflow_skill_triggers_total" {
			continue
		}
		if len(family.Metric) != 1 || family.Metric[0].Counter == nil || len(family.Metric[0].Label) != 0 {
			t.Fatal("expected a single unlabelled skill counter")
		}
		return family.Metric[0].Counter.GetValue()
	}
	t.Fatal("skill counter missing from default registry")
	return 0
}

func TestADKSkillTriggerWriteFailure(t *testing.T) {
	before := skillTriggerCount(t)
	gw := &skillTestGateway{skill: "refund"}
	in := RunInput{RuntimeConfigJSON: "{}", UserInput: "order", Skills: []skillrunner.Spec{{Name: "refund", Body: "pinned"}}}
	audit := &skillTriggerRecorder{}
	_, err := NewExecutor(nil, gw).WithAudit(audit).Run(t.Context(), in, captureEvent(func(_ context.Context, e Event) error {
		if e.Type == EventSkillTrigger {
			return errors.New("disconnected client")
		}
		return nil
	}))
	if err == nil || len(gw.requests) != 1 {
		t.Fatalf("expected to stop on trigger failure, got %v after %d requests", err, len(gw.requests))
	}
	// 发送失败发生在计数之后、写入审计之前。
	if len(audit.records) != 0 {
		t.Fatalf("unexpected audit after client disconnect: %v", audit.records)
	}
	if delta := skillTriggerCount(t) - before; delta != 1 {
		t.Fatalf("client disconnect: skill counter delta = %v, want 1", delta)
	}
}

func TestADKActiveSkillToolVisibility(t *testing.T) {
	// 同一 Executor 连续处理三次请求，每次都要重新从完整工具目录开始。
	gw := &skillTestGateway{skill: "refund"}
	executor := NewExecutor(nil, gw)
	executor.ConfigureTools(fixtureToolBuilder(func(_ context.Context, _, id string) (einotool.InvokableTool, domain.ToolIdentity, error) {
		names := map[string]string{"order-v1": "get_order", "stock-v1": "get_inventory"}
		return fixtureInvokable{name: names[id]}, domain.ToolIdentity{ToolID: names[id], VersionID: id}, nil
	}))
	const all = "get_order,get_inventory,skill"
	for _, tc := range []struct {
		name            string
		allowed         []string
		requiresNetwork bool
		want            string
	}{
		{"only bound and allowed", []string{"get_order", "unbound_tool"}, false, "get_order"},
		{"empty allowlist", nil, false, ""},
		{"activation denied", []string{"get_order"}, true, all},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gw.requests = nil
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			in := RunInput{
				RuntimeConfigJSON: "{}", UserInput: "/refund 订单 123", ToolVersionIDs: []string{"order-v1", "stock-v1"},
				Skills: []skillrunner.Spec{{Name: "refund", Body: "查询订单", AllowedTools: tc.allowed, RequiresNetwork: tc.requiresNetwork, DisableModelInvocation: true}},
			}
			_, err := executor.Run(ctx, in, captureEvent(func(_ context.Context, _ Event) error { return nil }))
			if err != nil {
				t.Fatal(err)
			}
			if len(gw.requests) != 2 {
				t.Fatalf("requests = %d", len(gw.requests))
			}
			for i, want := range []string{all, tc.want} {
				var names []string
				for _, info := range gw.requests[i].Tools {
					names = append(names, info.Name)
				}
				got := strings.Join(names, ",")
				t.Logf("model request %d tools = %q", i+1, got)
				if got != want {
					t.Errorf("request %d tools = %q, want %q", i+1, got, want)
				}
			}
		})
	}
}

type skillPolicyGateway struct {
	llm.Gateway
	calls    [][]llm.ToolCall
	requests []llm.GenerateRequest
}

func (g *skillPolicyGateway) Stream(_ context.Context, _, _ string, req llm.GenerateRequest) (llm.Stream, error) {
	i := len(g.requests)
	g.requests = append(g.requests, req)
	chunk := llm.StreamChunk{Content: "done"}
	if i < len(g.calls) {
		chunk = llm.StreamChunk{ToolCalls: g.calls[i]}
	}
	return &toolFixtureStream{chunks: []llm.StreamChunk{chunk, {Done: true, Model: "fixture"}}}, nil
}

type skillTriggerRecorder struct {
	records []domain.SkillTriggerInput
}

func (r *skillTriggerRecorder) RecordSkillTrigger(_ context.Context, in domain.SkillTriggerInput) {
	r.records = append(r.records, in)
}

func TestADKSkillTriggerAudit(t *testing.T) {
	for _, tc := range []struct {
		name, input, requested, wantVersion, wantSource string
	}{
		{"manual only", "/review order", "review", "review-v1", "user"},
		{"explicit", "/skill refund order", "refund", "refund-v2", "user"},
		{"automatic", "refund order", "refund", "refund-v2", "model"},
		{"model loads another skill", "/review order", "refund", "refund-v2", "model"},
		{"selected but not loaded", "/review order", "", "", ""},
		{"network denied", "/track order", "track", "", ""},
		{"hidden skill", "review order", "review", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var gw llm.Gateway = &skillPolicyGateway{}
			if tc.requested != "" {
				gw = &skillTestGateway{skill: tc.requested}
			}
			in := RunInput{
				WorkspaceID: "shop", ConversationID: "chat-42", AgentVersionID: "agent-v3",
				RuntimeConfigJSON: "{}", UserInput: tc.input,
				Skills: []skillrunner.Spec{
					{VersionID: "review-v1", Name: "review", Body: "check order", DisableModelInvocation: true},
					{VersionID: "refund-v2", Name: "refund", Body: "refund order"},
					{VersionID: "track-v1", Name: "track", Body: "track order", RequiresNetwork: true},
				},
			}
			audit := &skillTriggerRecorder{}
			executor := NewExecutor(nil, gw).WithAudit(audit)
			before := skillTriggerCount(t)
			_, err := executor.Run(t.Context(), in, captureEvent(func(context.Context, Event) error { return nil }))
			if err != nil {
				t.Fatal(err)
			}
			wantDelta := 1.0
			if tc.wantSource == "" {
				wantDelta = 0
			}
			delta := skillTriggerCount(t) - before
			t.Logf("skill counter delta = %v", delta)
			if delta != wantDelta {
				t.Fatalf("skill counter delta = %v, want %v", delta, wantDelta)
			}
			if tc.wantSource == "" {
				if len(audit.records) != 0 {
					t.Fatalf("unexpected audit records: %+v", audit.records)
				}
				return
			}
			want := domain.SkillTriggerInput{
				WorkspaceID: in.WorkspaceID, ConversationID: in.ConversationID,
				SkillVersionID: tc.wantVersion, SkillName: tc.requested, Source: tc.wantSource,
			}
			if len(audit.records) != 1 || audit.records[0] != want {
				t.Fatalf("audit records = %+v, want exactly one %+v", audit.records, want)
			}
		})
	}
}

func TestADKActiveSkillPolicy(t *testing.T) {
	call := func(index int, id, name, args string) llm.ToolCall {
		return llm.ToolCall{Index: &index, ID: id, Type: "function", Function: schema.FunctionCall{Name: name, Arguments: args}}
	}
	load := call(0, "load", "skill", `{"skill":"refund"}`)
	order := call(0, "order", "get_order", "{}")
	stock := call(1, "stock", "get_inventory", "{}")
	otherKB := call(1, "stockKB", "refund_lookup", `{"kb_id":"kb-stock"}`)
	retry := call(0, "retry", "refund_lookup", `{"kb_id":"kb-refund"}`)
	const batchReason = "error: tool call batch rejected because another call violated policy"
	const toolReason = `error: tool "get_inventory" not allowed by active skill "refund"`
	const kbReason = `error: knowledge base "kb-stock" is not allowed by active skill "refund"`
	for _, tc := range []struct {
		name    string
		batches [][]llm.ToolCall
		want    map[string]string
	}{
		{"hidden tool rejects batch", [][]llm.ToolCall{{load}, {order, stock}, {retry}}, map[string]string{"order": batchReason, "stock": toolReason}},
		{"agent KB outside skill rejects batch", [][]llm.ToolCall{{load}, {order, otherKB}, {retry}}, map[string]string{"order": batchReason, "stockKB": kbReason}},
		// 第一次批量检查时技能尚未激活。顺序执行到库存工具时，必须再检查当前技能。
		{"activation within batch", [][]llm.ToolCall{{load, stock}, {retry}}, map[string]string{"stock": toolReason}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			gateway := &skillPolicyGateway{calls: tc.batches}
			executor := NewExecutor(nil, gateway)
			var executions []string
			executor.ConfigureTools(fixtureToolBuilder(func(_ context.Context, _, name string) (einotool.InvokableTool, domain.ToolIdentity, error) {
				return recordingBatchTool{fixtureInvokable{name: name}, &executions}, domain.ToolIdentity{KBScoped: name == "refund_lookup"}, nil
			}))
			in := RunInput{RuntimeConfigJSON: "{}", UserInput: "/refund 123",
				KBIDs: []string{"kb-refund", "kb-stock"}, ToolVersionIDs: []string{"get_order", "get_inventory", "refund_lookup"},
				Skills: []skillrunner.Spec{{Name: "refund", Description: "refund orders", Body: "check order", AllowedTools: []string{"get_order", "refund_lookup"}, AllowedKBs: []string{"kb-refund"}}},
			}
			result, err := executor.Run(ctx, in, captureEvent(func(context.Context, Event) error { return nil }))
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("business executions: %v", executions)
			if len(executions) != 1 || executions[0] != `refund_lookup {"kb_id":"kb-refund"}` {
				t.Fatalf("unexpected business executions %v", executions)
			}
			if len(gateway.requests) != len(tc.batches)+1 || len(result.ToolResults) != len(tc.want)+1 {
				t.Fatalf("requests=%d results=%v", len(gateway.requests), result.ToolResults)
			}
			for id, reason := range tc.want {
				event, feedback := false, false
				for _, out := range result.ToolResults {
					if out.CallID == id && out.Status == "error" && out.Error == reason {
						event = true
					}
				}
				for _, msg := range gateway.requests[len(tc.batches)-1].Messages {
					if msg.Role == "tool" && msg.ToolCallID == id && msg.Content == reason {
						feedback = true
					}
				}
				if !event || !feedback {
					t.Errorf("call %s event=%v model=%v want %q", id, event, feedback, reason)
				}
			}
		})
	}
}

type networkToolVersions map[string]*tool.ExecutionConfig

func (v networkToolVersions) GetToolConfigByVersion(_ context.Context, _, versionID string) (*tool.ExecutionConfig, error) {
	if v[versionID] == nil {
		return nil, errors.New("unknown tool version")
	}
	return v[versionID], nil
}

func TestADKToolNetworkPolicy(t *testing.T) {
	var hits, localCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, `{"order":"123"}`)
	}))
	defer srv.Close()
	reg, err := tooling.NewRegistry(tool.NewEndpointPolicy([]string{"127.0.0.1"}, false))
	if err != nil {
		t.Fatal(err)
	}
	reg.RegisterSDK("lookup", tooling.ExecutorFunc(func(context.Context, json.RawMessage) (string, error) {
		localCalls.Add(1)
		return "local", nil
	}))
	reg.ConfigureVersionLoader(networkToolVersions{
		"order-v1":    {Tool: &domain.Tool{ID: "order", Name: "get_order", SourceType: "rest_api"}, VersionID: "order-v1", Config: &tool.ToolConfig{SourceType: "rest_api", EndpointConfig: map[string]any{"url": srv.URL}}},
		"internal-v1": {Tool: &domain.Tool{ID: "internal", Name: "lookup", SourceType: "internal_sdk"}, VersionID: "internal-v1", Config: &tool.ToolConfig{SourceType: "internal_sdk", EndpointConfig: map[string]any{"sdk_name": "lookup"}}},
	})
	call := func(i int, id, name, args string) llm.ToolCall {
		return llm.ToolCall{Index: &i, ID: id, Type: "function", Function: schema.FunctionCall{Name: name, Arguments: args}}
	}
	for _, tc := range []struct {
		name         string
		allow, skill bool
	}{
		{"denied without skill", false, false},
		{"denied with allowed skill tool", false, true},
		{"allowed with skill", true, true},
		{"allowed without skill", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hits.Store(0)
			localCalls.Store(0)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			in := RunInput{UserInput: "order 123", RuntimeConfigJSON: "{}", AllowNetwork: tc.allow, ToolVersionIDs: []string{"order-v1", "internal-v1"}}
			gw := &skillPolicyGateway{}
			if tc.skill {
				in.Skills = []skillrunner.Spec{{Name: "refund", Description: "refund policy", Body: "check order", AllowedTools: []string{"get_order", "lookup"}}}
				gw.calls = append(gw.calls, []llm.ToolCall{call(0, "load", "skill", `{"skill":"refund"}`)})
			}
			// 混合批次先请求本地工具，再请求 REST，最后一批单独重试本地工具。
			gw.calls = append(gw.calls, []llm.ToolCall{call(0, "local", "lookup", "{}"), call(1, "order", "get_order", `{"order_id":"123"}`)}, []llm.ToolCall{call(0, "retry", "lookup", "{}")})
			executor := NewExecutor(nil, gw)
			executor.ConfigureTools(reg)
			out, err := executor.Run(ctx, in, captureEvent(func(context.Context, Event) error { return nil }))
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("HTTP calls=%d, SDK calls=%d", hits.Load(), localCalls.Load())
			if len(out.ToolResults) != 3 || out.ToolResults[2].CallID != "retry" || out.ToolResults[2].Status != "success" {
				t.Fatalf("results: %+v", out.ToolResults)
			}
			first, second := out.ToolResults[0], out.ToolResults[1]
			if tc.allow {
				if hits.Load() != 1 || localCalls.Load() != 2 || first.Status != "success" || second.Status != "success" {
					t.Fatalf("allowed calls: %+v", out.ToolResults)
				}
			} else {
				if hits.Load() != 0 || localCalls.Load() != 1 || !strings.Contains(first.Error, "batch rejected") || !strings.Contains(second.Error, "requires network access") {
					t.Fatalf("network policy missed: %+v", out.ToolResults)
				}
			}
		})
	}
}

func TestADKMaxSteps(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		steps, batches, generations int
		exceeded                    bool
	}{
		{"one step direct answer", 1, 0, 1, false},
		{"one step executes both tools before stopping", 1, 1, 1, true},
		{"two steps include final answer", 2, 1, 2, false},
		{"legacy missing field permits six", 0, 5, 6, false},
		{"legacy missing field stops before seventh", 0, 6, 6, true},
		{"negative uses default", -1, 6, 6, true},
		{"explicit seventh step", 7, 6, 7, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			gateway := &skillPolicyGateway{}
			// 每次模型请求都返回同一批两次工具调用，最后一次请求直接作答。
			for i := 0; i < tc.batches; i++ {
				first, second := 0, 1
				gateway.calls = append(gateway.calls, []llm.ToolCall{
					{Index: &first, ID: fmt.Sprintf("order-%d", i), Type: "function", Function: schema.FunctionCall{Name: "get_order", Arguments: "{}"}},
					{Index: &second, ID: fmt.Sprintf("stock-%d", i), Type: "function", Function: schema.FunctionCall{Name: "get_inventory", Arguments: "{}"}},
				})
			}
			executor := NewExecutor(nil, gateway)
			var executions []string
			executor.ConfigureTools(fixtureToolBuilder(func(_ context.Context, _, name string) (einotool.InvokableTool, domain.ToolIdentity, error) {
				return recordingBatchTool{fixtureInvokable{name: name}, &executions}, domain.ToolIdentity{}, nil
			}))
			in := RunInput{UserInput: "order 123", RuntimeConfigJSON: "{}", ToolVersionIDs: []string{"get_order", "get_inventory"}, MaxSteps: tc.steps}
			result, err := executor.Run(ctx, in, captureEvent(func(context.Context, Event) error { return nil }))
			t.Logf("steps=%d generations=%d tools=%d error=%v", tc.steps, len(gateway.requests), len(executions), err)
			if tc.exceeded {
				if !errors.Is(err, adk.ErrExceedMaxIterations) {
					t.Fatalf("expected iteration limit, got %v", err)
				}
			} else if err != nil || result == nil || result.Content != "done" {
				t.Fatalf("expected final answer, got %+v, %v", result, err)
			}
			if len(gateway.requests) != tc.generations || len(executions) != 2*tc.batches {
				t.Fatalf("expected %d model requests and %d tools", tc.generations, 2*tc.batches)
			}
		})
	}
}
