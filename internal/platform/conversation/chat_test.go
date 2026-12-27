package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yz1qaq/asterflow/internal/domain"
	pg "github.com/yz1qaq/asterflow/internal/infrastructure/postgres/sqlc"
	"github.com/yz1qaq/asterflow/internal/platform/agent"
	"github.com/yz1qaq/asterflow/internal/platform/audit"
	"github.com/yz1qaq/asterflow/internal/platform/prompt"
	"github.com/yz1qaq/asterflow/internal/platform/skill"
	"github.com/yz1qaq/asterflow/internal/runtime/engine"
	"github.com/yz1qaq/asterflow/internal/runtime/llm"
)

type captureEmitter struct {
	mu     sync.Mutex
	events []engine.Event
}

func (e *captureEmitter) Emit(_ context.Context, event engine.Event) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append(e.events, event)
	return nil
}

type fakeRunner struct {
	result *engine.RunResult
	err    error
}

func (f fakeRunner) Run(_ context.Context, _ engine.RunInput, emit engine.Emitter) (*engine.RunResult, error) {
	if f.err != nil {
		return nil, f.err
	}
	if err := emit.Emit(context.Background(), engine.Event{Seq: 1, Type: engine.EventModelDelta,
		Data: engine.EncodeData(engine.ModelDelta{Content: f.result.Content})}); err != nil {
		return nil, err
	}
	return f.result, nil
}

type testKBOwners map[string]string

func (owners testKBOwners) KBExists(_ context.Context, workspaceID, kbID string) (bool, error) {
	return owners[kbID] == workspaceID, nil
}

func TestConversationRunTurn(t *testing.T) {
	pool := newConversationTestPool(t)
	ctx := context.Background()
	agents := agent.NewPostgresStore(pool)
	a := &domain.Agent{ID: uuid.NewString(), WorkspaceID: "space-a", Name: "Support"}
	toolV1, toolV2 := uuid.NewString(), uuid.NewString()
	kbV1, kbV2 := uuid.NewString(), uuid.NewString()
	v1 := &domain.AgentVersion{
		ID: uuid.NewString(), CreatedBy: "owner",
		SnapshotJSON: `{"system_prompt":"hi","model_profile_version_id":"m1","tool_version_ids":["` + toolV1 + `"],"kb_ids":["` + kbV1 + `"]}`,
	}
	if err := agents.CreateAgentWithInitialVersion(ctx, a, v1); err != nil {
		t.Fatal(err)
	}
	agentSvc := agent.NewService(agents, nil, nil)
	owners := testKBOwners{kbV1: a.WorkspaceID, kbV2: a.WorkspaceID}
	agentSvc.ConfigureKBResolver(owners)
	store := NewPostgresStore(pool)
	conv := &domain.Conversation{ID: uuid.NewString(), WorkspaceID: "space-a", AgentID: a.ID, AgentVersionID: v1.ID, UserID: "user-1"}
	if err := store.CreateConversation(ctx, conv); err != nil {
		t.Fatal(err)
	}

	v2 := &domain.AgentVersion{
		ID: uuid.NewString(), AgentID: a.ID, CreatedBy: "owner",
		SnapshotJSON: `{"tool_version_ids":["` + toolV2 + `"],"kb_ids":["` + kbV2 + `"]}`,
	}
	if err := agents.AppendAgentVersion(ctx, a.WorkspaceID, v2); err != nil {
		t.Fatal(err)
	}
	if err := agentSvc.Promote(ctx, a.WorkspaceID, a.ID, "dev", v2.ID); err != nil {
		t.Fatal(err)
	}

	replyRunner := fakeRunner{result: &engine.RunResult{Content: "hello", Model: "m", Usage: llm.Usage{TotalTokens: 3}, NextSeq: 1}}
	runCalls := 0
	runner := chatRunnerFunc(func(ctx context.Context, in engine.RunInput, emit engine.Emitter) (*engine.RunResult, error) {
		runCalls++
		if !reflect.DeepEqual(in.KBIDs, []string{kbV1}) {
			t.Fatalf("runner got KB IDs %v, want pinned version scope %s", in.KBIDs, kbV1)
		}
		if in.AgentVersionID != v1.ID || !reflect.DeepEqual(in.ToolVersionIDs, []string{toolV1}) {
			t.Fatalf("runner got Agent version %s and tool versions %v", in.AgentVersionID, in.ToolVersionIDs)
		}
		return replyRunner.Run(ctx, in, emit)
	})
	svc := NewService(store, agentSvc, nil, runner)
	emit := &captureEmitter{}
	reply, err := svc.RunTurn(ctx, ChatTurnRequest{WorkspaceID: "space-a", UserID: "user-1", ConversationID: conv.ID, Input: "hi"}, emit)
	if err != nil || reply.Role != "assistant" || reply.Content != "hello" {
		t.Fatalf("run turn = %+v, %v", reply, err)
	}
	if len(emit.events) != 2 || emit.events[0].Type != engine.EventModelDelta || emit.events[1].Type != engine.EventRunCompleted || emit.events[1].Seq != 2 {
		t.Fatalf("events = %+v", emit.events)
	}
	messages, err := store.ListMessages(ctx, "space-a", conv.ID)
	if err != nil || len(messages) != 2 || messages[0].Role != "user" || messages[1].Role != "assistant" {
		t.Fatalf("messages = %+v, %v", messages, err)
	}
	if got, err := store.GetConversation(ctx, "space-a", conv.ID); err != nil || got.Status != "active" {
		t.Fatalf("conversation = %+v, %v", got, err)
	}
	// 旧版本仍存在，但当前空间已失去这个库；本轮必须在调用引擎前结束。
	delete(owners, kbV1)
	_, err = svc.RunTurn(ctx, ChatTurnRequest{WorkspaceID: a.WorkspaceID, UserID: conv.UserID, ConversationID: conv.ID, Input: "again"}, &captureEmitter{})
	if !errors.Is(err, agent.ErrKBNotVisible) || runCalls != 1 {
		t.Fatalf("inaccessible KB: error=%v, runner calls=%d", err, runCalls)
	}
	owners[kbV1] = a.WorkspaceID
	probeToken, _, err := store.ClaimTurn(ctx, "space-a", conv.ID, 30)
	if err != nil {
		t.Fatalf("lease must be released after scope check failure: %v", err)
	}
	if err := store.ReleaseTurn(ctx, "space-a", conv.ID, probeToken, "active"); err != nil {
		t.Fatal(err)
	}
	_ = store.ReleaseTurn(ctx, "space-a", conv.ID, "invalid", "active")

	if _, err := svc.RunTurn(ctx, ChatTurnRequest{WorkspaceID: "space-a", UserID: "user-2", ConversationID: conv.ID, Input: "hi"}, &captureEmitter{}); !errors.Is(err, ErrConversationNotFound) {
		t.Fatalf("other user turn = %v", err)
	}
	if _, err := svc.RunTurn(ctx, ChatTurnRequest{WorkspaceID: "space-a", UserID: "user-1", ConversationID: conv.ID, Input: " "}, &captureEmitter{}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("blank input = %v", err)
	}

	token, _, err := store.ClaimTurn(ctx, "space-a", conv.ID, 30)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunTurn(ctx, ChatTurnRequest{WorkspaceID: "space-a", UserID: "user-1", ConversationID: conv.ID, Input: "hi"}, &captureEmitter{}); !errors.Is(err, ErrTurnBusy) {
		t.Fatalf("busy turn = %v", err)
	}
	if err := store.ReleaseTurn(ctx, "space-a", conv.ID, token, "active"); err != nil {
		t.Fatal(err)
	}

	failing := NewService(store, agentSvc, nil, fakeRunner{err: errors.New("model down")})
	if _, err := failing.RunTurn(ctx, ChatTurnRequest{WorkspaceID: "space-a", UserID: "user-1", ConversationID: conv.ID, Input: "again"}, &captureEmitter{}); err == nil {
		t.Fatal("runner failure accepted")
	}
	if messages, err := store.ListMessages(ctx, "space-a", conv.ID); err != nil || len(messages) != 2 {
		t.Fatalf("failed turn must not save messages: %+v, %v", messages, err)
	}
	if _, _, err := store.ClaimTurn(ctx, "space-a", conv.ID, 30); err != nil {
		t.Fatalf("failed turn must release the lease: %v", err)
	}

	if _, err := NewService(store, agentSvc, nil, nil).RunTurn(ctx, ChatTurnRequest{WorkspaceID: "space-a", UserID: "user-1", ConversationID: conv.ID, Input: "hi"}, &captureEmitter{}); err == nil {
		t.Fatal("missing executor accepted")
	}
}

type historyRecordingGateway struct {
	llm.Gateway
	requests []llm.GenerateRequest
}

func (g *historyRecordingGateway) Stream(_ context.Context, _, _ string, req llm.GenerateRequest) (llm.Stream, error) {
	g.requests = append(g.requests, req)
	return historyReplyStream{}, nil
}

type historyReplyStream struct{}

func (historyReplyStream) Recv(context.Context) (*llm.StreamChunk, error) {
	return &llm.StreamChunk{Content: "已记录", Done: true}, nil
}

func (historyReplyStream) Close() error { return nil }

func TestConversationRunTurnReplaysHistory(t *testing.T) {
	pool := newConversationTestPool(t)
	ctx := context.Background()
	agents := agent.NewPostgresStore(pool)
	a := &domain.Agent{ID: uuid.NewString(), WorkspaceID: "space-a", Name: "Support"}
	v := &domain.AgentVersion{ID: uuid.NewString(), SnapshotJSON: `{}`, CreatedBy: "owner"}
	if err := agents.CreateAgentWithInitialVersion(ctx, a, v); err != nil {
		t.Fatal(err)
	}
	store := NewPostgresStore(pool)
	gateway := &historyRecordingGateway{}
	svc := NewService(store, agent.NewService(agents, nil, nil), nil, engine.NewExecutor(nil, gateway))

	createConversation := func(t *testing.T) *domain.Conversation {
		t.Helper()
		conv := &domain.Conversation{
			ID: uuid.NewString(), WorkspaceID: a.WorkspaceID, AgentID: a.ID,
			AgentVersionID: v.ID, UserID: "user-1", RuntimeConfigJSON: `{"system_prompt":"你是客服"}`,
		}
		if err := store.CreateConversation(ctx, conv); err != nil {
			t.Fatal(err)
		}
		return conv
	}
	run := func(t *testing.T, conv *domain.Conversation, input string) llm.GenerateRequest {
		t.Helper()
		count := len(gateway.requests)
		_, err := svc.RunTurn(ctx, ChatTurnRequest{
			WorkspaceID: conv.WorkspaceID, UserID: conv.UserID, ConversationID: conv.ID, Input: input,
		}, &captureEmitter{})
		if err != nil {
			t.Fatal(err)
		}
		if len(gateway.requests) != count+1 {
			t.Fatalf("model requests = %d, want %d", len(gateway.requests), count+1)
		}
		return gateway.requests[count]
	}
	assertMessages := func(t *testing.T, req llm.GenerateRequest, want []llm.Message) {
		t.Helper()
		if req.SystemPrompt != "你是客服" || !reflect.DeepEqual(req.Messages, want) {
			t.Fatalf("system = %q, model messages = %+v, want %+v", req.SystemPrompt, req.Messages, want)
		}
	}

	t.Run("second turn", func(t *testing.T) {
		conv := createConversation(t)
		first := llm.Message{Role: "user", Content: "我的订单号是 ORD-42"}
		second := llm.Message{Role: "user", Content: "刚才的订单号是多少？"}
		assertMessages(t, run(t, conv, first.Content), []llm.Message{first})
		assertMessages(t, run(t, conv, second.Content), []llm.Message{
			first, {Role: "assistant", Content: "已记录"}, second,
		})
	})

	t.Run("latest ten", func(t *testing.T) {
		conv := createConversation(t)
		token, _, err := store.ClaimTurn(ctx, conv.WorkspaceID, conv.ID, 60)
		if err != nil {
			t.Fatal(err)
		}
		var stored []*domain.Message
		var expected []llm.Message
		for i := range 12 {
			role := "user"
			if i%2 == 1 {
				role = "assistant"
			}
			content := strconv.Itoa(i)
			stored = append(stored, &domain.Message{
				ID: uuid.NewString(), ConversationID: conv.ID, Role: role, Content: content,
			})
			expected = append(expected, llm.Message{Role: role, Content: content})
		}
		if err := store.CommitTurn(ctx, conv.WorkspaceID, conv.ID, token, stored, "active", nil); err != nil {
			t.Fatal(err)
		}
		current := llm.Message{Role: "user", Content: "新问题"}
		want := append(expected[2:], current)
		assertMessages(t, run(t, conv, current.Content), want)
	})
}

type userTemplateStore struct {
	prompt.Store
	versions map[string]*prompt.PromptVersion
}

func (s userTemplateStore) GetPromptVersion(_ context.Context, workspaceID, versionID string) (*prompt.PromptVersion, error) {
	version := s.versions[versionID]
	if workspaceID != "space-a" || version == nil {
		return nil, prompt.ErrPromptVersionNotFound
	}
	return version, nil
}

func seedChatPromptVersion(t *testing.T, pool *pgxpool.Pool, workspaceID string, version *prompt.PromptVersion, number int) {
	t.Helper()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, "INSERT INTO workspaces (id, name) VALUES ($1, $1) ON CONFLICT DO NOTHING", workspaceID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO prompts (id, workspace_id, name) VALUES ($1, $2, 'Chat') ON CONFLICT DO NOTHING",
		uuid.MustParse(version.PromptID), workspaceID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO prompt_versions (id, prompt_id, version, template) VALUES ($1, $2, $3, $4)",
		uuid.MustParse(version.ID), uuid.MustParse(version.PromptID), number, version.Template); err != nil {
		t.Fatal(err)
	}
}

func TestConversationFirstTurnUserTemplate(t *testing.T) {
	pool := newConversationTestPool(t)
	ctx := context.Background()
	a := &domain.Agent{ID: uuid.NewString(), WorkspaceID: "space-a", Name: "Support"}
	v := &domain.AgentVersion{ID: uuid.NewString(), SnapshotJSON: `{}`, CreatedBy: "owner"}
	if err := agent.NewPostgresStore(pool).CreateAgentWithInitialVersion(ctx, a, v); err != nil {
		t.Fatal(err)
	}
	template := &prompt.PromptVersion{
		ID: uuid.NewString(), PromptID: uuid.NewString(), Template: "核对订单 {{.order_id}}",
		VariablesSchema: `{"required":["order_id"]}`,
	}
	seedChatPromptVersion(t, pool, a.WorkspaceID, template, 1)
	store := NewPostgresStore(pool)
	gateway := &historyRecordingGateway{}
	renderer := prompt.NewService(userTemplateStore{versions: map[string]*prompt.PromptVersion{template.ID: template}}, nil)
	svc := NewService(store, agent.NewService(agent.NewPostgresStore(pool), nil, nil), nil, engine.NewExecutor(renderer, gateway))

	for _, tt := range []struct {
		name  string
		input string
		vars  map[string]any
		want  string
	}{
		{name: "plain text with a bound template", input: "你好", want: "你好"},
		{name: "vars only", vars: map[string]any{"order_id": "ORD-42"}, want: "核对订单 ORD-42"},
		{name: "vars and supplemental input", input: "  用中文回答  ", vars: map[string]any{"order_id": "ORD-42"}, want: "核对订单 ORD-42\n\n# 补充说明\n\n用中文回答"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			conv := &domain.Conversation{
				ID: uuid.NewString(), WorkspaceID: a.WorkspaceID, AgentID: a.ID, AgentVersionID: v.ID,
				UserID: "user-1", RuntimeConfigJSON: `{"user_prompt_version_id":"` + template.ID + `","user_prompt_experiment":"exp-1","user_prompt_variant":"candidate"}`,
			}
			if err := store.CreateConversation(ctx, conv); err != nil {
				t.Fatal(err)
			}
			req := ChatTurnRequest{WorkspaceID: a.WorkspaceID, UserID: conv.UserID, ConversationID: conv.ID}
			count := len(gateway.requests)
			req.Vars = map[string]any{}
			if _, err := svc.RunTurn(ctx, req, &captureEmitter{}); !errors.Is(err, prompt.ErrInvalidArgument) {
				t.Fatalf("missing template variable = %v", err)
			}
			req.Input, req.Vars = tt.input, tt.vars
			if _, err := svc.RunTurn(ctx, req, &captureEmitter{}); err != nil {
				t.Fatal(err)
			}
			if len(gateway.requests) != count+1 {
				t.Fatalf("model requests after invalid and valid turn = %d", len(gateway.requests)-count)
			}
			if got := gateway.requests[count].Messages; len(got) != 1 || got[0].Content != tt.want {
				t.Fatalf("first sent message = %+v, want %q", got, tt.want)
			}
			if tt.vars != nil {
				saved, err := store.GetConversation(ctx, conv.WorkspaceID, conv.ID)
				if err != nil {
					t.Fatal(err)
				}
				var snapshot domain.UserPromptSnapshot
				if err := json.Unmarshal([]byte(saved.RuntimeConfigJSON), &snapshot); err != nil {
					t.Fatal(err)
				}
				if snapshot.ExperimentID != "exp-1" || snapshot.ExperimentVariant != "candidate" || snapshot.Rendered != tt.want {
					t.Fatalf("saved default experiment attribution = %+v", snapshot)
				}
			}
			req.Input, req.Vars = "继续", map[string]any{}
			if _, err := svc.RunTurn(ctx, req, &captureEmitter{}); !errors.Is(err, ErrInvalidArgument) {
				t.Fatalf("unexpected vars on later turn = %v", err)
			}
			req.Vars = nil
			if _, err := svc.RunTurn(ctx, req, &captureEmitter{}); err != nil {
				t.Fatal(err)
			}
			if len(gateway.requests) != count+2 {
				t.Fatalf("model requests = %d, want %d", len(gateway.requests), count+2)
			}
			if got := gateway.requests[count+1].Messages; len(got) != 3 || got[0].Content != tt.want || got[2].Content != "继续" {
				t.Fatalf("continued turn model messages = %+v", got)
			}
			messages, err := store.ListMessages(ctx, a.WorkspaceID, conv.ID)
			if err != nil || len(messages) != 4 || messages[0].Content != tt.want {
				t.Fatalf("persisted messages = %+v, %v", messages, err)
			}
		})
	}
}

func TestConversationSelectsFirstTurnTemplateVersion(t *testing.T) {
	pool := newConversationTestPool(t)
	ctx := context.Background()
	agents := agent.NewPostgresStore(pool)
	promptID := uuid.NewString()
	a := &domain.Agent{ID: uuid.NewString(), WorkspaceID: "space-a", Name: "Support"}
	v := &domain.AgentVersion{
		ID: uuid.NewString(), CreatedBy: "owner",
		SnapshotJSON: `{"user_prompt_id":"` + promptID + `"}`,
	}
	if err := agents.CreateAgentWithInitialVersion(ctx, a, v); err != nil {
		t.Fatal(err)
	}
	defaultVersion := &prompt.PromptVersion{ID: uuid.NewString(), PromptID: promptID, Template: "default"}
	chosen := &prompt.PromptVersion{ID: uuid.NewString(), PromptID: promptID, Template: "查询 {{.order_id}}"}
	otherPrompt := &prompt.PromptVersion{ID: uuid.NewString(), PromptID: uuid.NewString(), Template: "wrong"}
	seedChatPromptVersion(t, pool, a.WorkspaceID, chosen, 2)
	renderer := prompt.NewService(userTemplateStore{versions: map[string]*prompt.PromptVersion{
		defaultVersion.ID: defaultVersion, chosen.ID: chosen, otherPrompt.ID: otherPrompt,
	}}, nil)
	store := NewPostgresStore(pool)
	gateway := &historyRecordingGateway{}
	svc := NewService(store, agent.NewService(agents, nil, nil), nil, engine.NewExecutor(renderer, gateway))
	conv := &domain.Conversation{
		ID: uuid.NewString(), WorkspaceID: a.WorkspaceID,
		AgentID: a.ID, AgentVersionID: v.ID, UserID: "user-1",
		RuntimeConfigJSON: `{"system_prompt":"客服指令","user_prompt_version_id":"` + defaultVersion.ID + `","user_prompt_experiment":"exp-1","user_prompt_variant":"candidate"}`,
	}
	if err := store.CreateConversation(ctx, conv); err != nil {
		t.Fatal(err)
	}
	req := ChatTurnRequest{
		WorkspaceID: a.WorkspaceID, UserID: conv.UserID, ConversationID: conv.ID,
		Input: "普通文本", UserPromptVersionID: chosen.ID,
	}
	if _, err := svc.RunTurn(ctx, req, &captureEmitter{}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("version without vars = %v", err)
	}
	req.Input = ""
	req.Vars = map[string]any{"order_id": "ORD-42"}
	for _, tc := range []struct {
		id  string
		err error
	}{
		{otherPrompt.ID, prompt.ErrPromptVersionNotFound},
		{uuid.NewString(), prompt.ErrPromptVersionNotFound},
		{"invalid-uuid", prompt.ErrInvalidArgument},
	} {
		req.UserPromptVersionID = tc.id
		if _, err := svc.RunTurn(ctx, req, &captureEmitter{}); !errors.Is(err, tc.err) {
			t.Fatalf("reject selected version %q: %v", tc.id, err)
		}
	}
	if len(gateway.requests) != 0 {
		t.Fatalf("invalid selection reached the model %d times", len(gateway.requests))
	}
	req.UserPromptVersionID = " " + chosen.ID + " "
	events := &captureEmitter{}
	if _, err := svc.RunTurn(ctx, req, events); err != nil {
		t.Fatal(err)
	}
	if len(gateway.requests) != 1 {
		t.Fatalf("model requests = %d", len(gateway.requests))
	}
	if got := gateway.requests[0].Messages; len(got) != 1 || got[0].Content != "查询 ORD-42" {
		t.Fatalf("model messages = %+v", got)
	}
	var resolved engine.PromptResolved
	if len(events.events) < 2 || events.events[1].Type != engine.EventPromptResolved {
		t.Fatalf("expected prompt_resolved, got %+v", events.events)
	}
	if err := json.Unmarshal(events.events[1].Data, &resolved); err != nil || resolved.UserVersionID != chosen.ID {
		t.Fatalf("selected version in event = %+v, %v", resolved, err)
	}
	if _, err := svc.RunTurn(ctx, req, &captureEmitter{}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("later version selection = %v", err)
	}
	req.Input, req.Vars, req.UserPromptVersionID = "继续", nil, ""
	if _, err := svc.RunTurn(ctx, req, &captureEmitter{}); err != nil {
		t.Fatal(err)
	}
	saved, err := store.GetConversation(ctx, a.WorkspaceID, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gateway.requests[1].SystemPrompt != "客服指令" {
		t.Fatalf("system prompt lost: %q", gateway.requests[1].SystemPrompt)
	}
	var snapshot domain.UserPromptSnapshot
	if err := json.Unmarshal([]byte(saved.RuntimeConfigJSON), &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.VersionID != chosen.ID || snapshot.Rendered != "查询 ORD-42" ||
		snapshot.ExperimentID != "" || snapshot.ExperimentVariant != "" ||
		!reflect.DeepEqual(snapshot.Variables, map[string]any{"order_id": "ORD-42"}) {
		t.Fatalf("saved user prompt snapshot = %+v", snapshot)
	}

}

type chatRunnerFunc func(context.Context, engine.RunInput, engine.Emitter) (*engine.RunResult, error)

func (f chatRunnerFunc) Run(ctx context.Context, in engine.RunInput, emit engine.Emitter) (*engine.RunResult, error) {
	return f(ctx, in, emit)
}

type failingRenewalStore struct{ Store }

func (failingRenewalStore) RenewTurn(context.Context, string, string, string, int32) error {
	return ErrTurnLost
}

type delayedCommitStore struct {
	Store
	started chan struct{}
	proceed chan struct{}
}

func (s delayedCommitStore) CommitTurn(ctx context.Context, workspaceID, conversationID, token string, messages []*domain.Message, status string, snapshot []byte) error {
	close(s.started)
	select {
	case <-s.proceed:
		return s.Store.CommitTurn(ctx, workspaceID, conversationID, token, messages, status, snapshot)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestConversationLongTurnRenewsAndSyncCollectsDeltas(t *testing.T) {
	pool := newConversationTestPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	agentStore := agent.NewPostgresStore(pool)
	a := &domain.Agent{ID: uuid.NewString(), WorkspaceID: "space-a", Name: "Support"}
	version := &domain.AgentVersion{ID: uuid.NewString(), CreatedBy: "owner", SnapshotJSON: `{}`}
	if err := agentStore.CreateAgentWithInitialVersion(ctx, a, version); err != nil {
		t.Fatal(err)
	}
	store := NewPostgresStore(pool)
	conv := &domain.Conversation{
		ID: uuid.NewString(), WorkspaceID: a.WorkspaceID, AgentID: a.ID, AgentVersionID: version.ID, UserID: "user-1",
	}
	if err := store.CreateConversation(ctx, conv); err != nil {
		t.Fatal(err)
	}
	req := ChatTurnRequest{WorkspaceID: a.WorkspaceID, ConversationID: conv.ID, UserID: conv.UserID, Input: "hello"}
	started, release := make(chan engine.RunInput, 1), make(chan struct{})
	commit := delayedCommitStore{Store: store, started: make(chan struct{}), proceed: make(chan struct{})}
	agentSvc := agent.NewService(agentStore, nil, nil)
	svc := NewService(commit, agentSvc, nil, chatRunnerFunc(func(ctx context.Context, in engine.RunInput, emit engine.Emitter) (*engine.RunResult, error) {
		started <- in
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		for i, delta := range []string{"hel", "lo"} {
			if err := emit.Emit(ctx, engine.Event{Seq: int64(i + 1), Type: engine.EventModelDelta,
				Data: engine.EncodeData(engine.ModelDelta{Content: delta})}); err != nil {
				return nil, err
			}
		}
		return &engine.RunResult{Content: "hello", NextSeq: 2}, nil
	}))
	svc.turnLeaseSeconds = 1
	svc.turnRenewInterval = 100 * time.Millisecond

	type syncOutcome struct {
		content string
		err     error
	}
	outcome := make(chan syncOutcome, 1)
	go func() {
		content, err := svc.Chat(ctx, req)
		outcome <- syncOutcome{content, err}
	}()
	select {
	case input := <-started:
		if input.AgentVersionID != version.ID || input.TurnRevision != 1 {
			t.Fatalf("runner input = %+v", input)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	// Wait beyond the original lease window; another request must still be rejected.
	time.Sleep(1200 * time.Millisecond)
	if _, _, err := store.ClaimTurn(ctx, conv.WorkspaceID, conv.ID, 60); !errors.Is(err, ErrTurnBusy) {
		t.Fatalf("renewed turn could be taken over: %v", err)
	}
	close(release)
	select {
	case <-commit.started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	time.Sleep(1200 * time.Millisecond)
	if _, _, err := store.ClaimTurn(ctx, conv.WorkspaceID, conv.ID, 60); !errors.Is(err, ErrTurnBusy) {
		t.Fatalf("turn could be taken over during persistence: %v", err)
	}
	close(commit.proceed)
	select {
	case got := <-outcome:
		if got.err != nil || got.content != "hello" {
			t.Fatalf("synchronous chat = %+v", got)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	messages, err := store.ListMessages(ctx, conv.WorkspaceID, conv.ID)
	if err != nil || len(messages) != 2 || messages[1].Content != "hello" {
		t.Fatalf("saved messages = %+v, %v", messages, err)
	}

	broken := NewService(failingRenewalStore{store}, agentSvc, nil, chatRunnerFunc(func(ctx context.Context, _ engine.RunInput, emit engine.Emitter) (*engine.RunResult, error) {
		if err := emit.Emit(ctx, engine.Event{Seq: 1, Type: engine.EventRunStarted}); err != nil {
			return nil, err
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}))
	broken.turnRenewInterval = 20 * time.Millisecond
	events := &captureEmitter{}
	if _, err := broken.RunTurn(ctx, req, events); !errors.Is(err, ErrTurnLost) {
		t.Fatalf("lost lease did not cancel the run: %v", err)
	}
	if len(events.events) != 2 || events.events[1].Type != engine.EventRunFailed ||
		!strings.Contains(string(events.events[1].Data), "turn_lease_lost") {
		t.Fatalf("lost lease events = %+v", events.events)
	}
	if history, err := store.ListMessages(ctx, conv.WorkspaceID, conv.ID); err != nil || len(history) != 2 {
		t.Fatalf("failed renewal appended messages: %+v, %v", history, err)
	}
	probe, _, err := store.ClaimTurn(ctx, conv.WorkspaceID, conv.ID, 60)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ReleaseTurn(ctx, conv.WorkspaceID, conv.ID, probe, "active"); err != nil {
		t.Fatal(err)
	}
}

func TestRunTurnPersistsToolTranscriptAndRelationalCall(t *testing.T) {
	pool := newConversationTestPool(t)
	ctx := context.Background()
	agents := agent.NewPostgresStore(pool)
	a := &domain.Agent{ID: uuid.NewString(), WorkspaceID: "space-a", Name: "Support"}
	v := &domain.AgentVersion{ID: uuid.NewString(), SnapshotJSON: "{}", CreatedBy: "owner"}
	if err := agents.CreateAgentWithInitialVersion(ctx, a, v); err != nil {
		t.Fatal(err)
	}
	store := NewPostgresStore(pool)
	conv := &domain.Conversation{ID: uuid.NewString(), WorkspaceID: a.WorkspaceID, AgentID: a.ID,
		AgentVersionID: v.ID, UserID: "user-1", RuntimeConfigJSON: "{}"}
	if err := store.CreateConversation(ctx, conv); err != nil {
		t.Fatal(err)
	}
	const providerID = "call_same_from_provider"
	toolID, versionID := uuid.NewString(), uuid.NewString()
	const output = "error: tool execution failed"
	run := chatRunnerFunc(func(context.Context, engine.RunInput, engine.Emitter) (*engine.RunResult, error) {
		return &engine.RunResult{
			Content: "请补充订单号",
			ToolMessages: []*schema.Message{
				schema.AssistantMessage("", []schema.ToolCall{{ID: providerID, Type: "function",
					Function: schema.FunctionCall{Name: "get_order", Arguments: "invalid json"}}}),
				schema.ToolMessage(output, providerID),
			},
			ToolResults:    []engine.ToolResultEvent{{CallID: providerID, Error: "工具执行失败", LatencyMs: 7}},
			ToolIdentities: map[string]domain.ToolIdentity{"get_order": {ToolID: toolID, VersionID: versionID}},
		}, nil
	})
	svc := NewService(store, agent.NewService(agents, nil, nil), nil, run)
	req := ChatTurnRequest{WorkspaceID: conv.WorkspaceID, ConversationID: conv.ID, UserID: conv.UserID, Input: "查询订单"}
	if _, err := svc.RunTurn(ctx, req, &captureEmitter{}); err != nil {
		t.Fatal(err)
	}
	msgs, err := store.ListMessages(ctx, conv.WorkspaceID, conv.ID)
	if err != nil || len(msgs) != 4 || len(msgs[1].ToolCalls) != 1 || msgs[2].ToolCallID == nil {
		t.Fatalf("incorrect transcript: %+v (%v)", msgs, err)
	}
	call := msgs[1].ToolCalls[0]
	if _, err := uuid.Parse(call.ID); err != nil || call.ProviderCallID != providerID ||
		*msgs[2].ToolCallID != providerID || call.Args != "invalid json" || call.Result != output {
		t.Fatalf("wrong message or call identity: %+v %+v", call, msgs[2])
	}
	var rawArgs, rawResult, id, failure string
	var storedToolID *string
	var latency int
	if err := pool.QueryRow(ctx, "SELECT args::text, result::text, tool_id::text, tool_version_id::text, error, latency_ms FROM tool_calls WHERE id::text = $1", call.ID).
		Scan(&rawArgs, &rawResult, &storedToolID, &id, &failure, &latency); err != nil {
		t.Fatal(err)
	}
	if storedToolID == nil || *storedToolID != toolID || call.ToolID != toolID {
		t.Fatalf("tool identity from message and DB: want %s, message has %q, DB has %v", toolID, call.ToolID, storedToolID)
	}
	var storedOutput string
	if err := json.Unmarshal([]byte(rawResult), &storedOutput); err != nil || rawArgs != "{}" || storedOutput != output ||
		id != versionID || failure != "工具执行失败" || latency != 7 {
		t.Fatalf("unexpected relational row: %s %s %s %s %d (%v)", rawArgs, rawResult, id, failure, latency, err)
	}
}

// 技能调用由测试模型发起，加载、审计与会话保存使用真实实现。
type pinnedSkillGateway struct {
	llm.Gateway
	calls int
}

func (g *pinnedSkillGateway) Stream(_ context.Context, _, _ string, req llm.GenerateRequest) (llm.Stream, error) {
	g.calls++
	if g.calls%2 == 0 {
		last := req.Messages[len(req.Messages)-1]
		if last.Role != "tool" || !strings.Contains(last.Content, "pinned-v1-body") {
			return nil, errors.New("expected pinned v1 skill before answering")
		}
		return historyReplyStream{}, nil
	}
	return pinnedSkillStream{}, nil
}

type pinnedSkillStream struct{}

func (pinnedSkillStream) Recv(context.Context) (*llm.StreamChunk, error) {
	idx := 0
	return &llm.StreamChunk{Done: true, ToolCalls: []llm.ToolCall{{
		Index: &idx, ID: uuid.NewString(), Type: "function",
		Function: schema.FunctionCall{Name: "skill", Arguments: `{"skill":"refund"}`},
	}}}, nil
}

func (pinnedSkillStream) Close() error { return nil }

func TestRunTurnPinnedSkills(t *testing.T) {
	ctx := t.Context()
	pool := newConversationTestPool(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"000017_skills.up.sql", "000018_skill_subscription_unique.up.sql", "000019_skill_triggers.up.sql"} {
		sql, err := os.ReadFile("../../../migrations/" + name)
		must(err)
		_, err = pool.Exec(ctx, string(sql))
		must(err)
	}
	skills := skill.NewService(skill.NewPostgresStore(pg.New(pool)), nil)
	sk, one, err := skills.CreateSkill(ctx, skill.CreateSkillRequest{WorkspaceID: "shop", CreatedBy: "u", SkillMD: "---\nname: refund\ndescription: order\n---\npinned-v1-body"})
	must(err)
	must(skills.Publish(ctx, one.ID))
	two, err := skills.CreateVersion(ctx, sk.ID, "shop", "---\nname: refund\ndescription: order\n---\nnew-v2-body", "u")
	must(err)
	must(skills.Publish(ctx, two.ID))
	agents := agent.NewPostgresStore(pool)
	svc := agent.NewService(agents, nil, nil)
	svc.ConfigureSkillResolver(skills)
	no := false
	a, v, err := svc.CreateAgent(ctx, agent.CreateAgentRequest{WorkspaceID: "shop", Name: "support", CreatedBy: "u", VersionInput: agent.VersionInput{SkillVersionIDs: []string{one.ID}, AllowNetwork: &no, MaxSteps: 3}})
	must(err)
	calls := 0
	runner := chatRunnerFunc(func(ctx context.Context, in engine.RunInput, emit engine.Emitter) (*engine.RunResult, error) {
		calls++
		if in.MaxSteps != 3 {
			t.Fatalf("pinned v1 max_steps = %d, want 3", in.MaxSteps)
		}
		if in.AgentVersionID != v.ID || in.AllowNetwork || len(in.Skills) != 1 || in.Skills[0].Body != "pinned-v1-body" || in.Skills[0].VersionID != one.ID {
			t.Fatalf("wrong pinned agent %q, network %t, skills %d", in.AgentVersionID, in.AllowNetwork, len(in.Skills))
		}
		return &engine.RunResult{Content: "hello", NextSeq: 1}, nil
	})
	c := NewService(NewPostgresStore(pool), svc, nil, runner)
	conv, err := c.Create(ctx, CreateConversationRequest{WorkspaceID: "shop", UserID: "u", AgentID: a.ID, AgentVersionID: v.ID})
	must(err)
	v2, err := svc.AppendVersion(ctx, "shop", a.ID, agent.VersionInput{SkillVersionIDs: []string{two.ID}}, "u")
	must(err)
	must(svc.Promote(ctx, "shop", a.ID, "dev", v2.ID))
	must(skills.Subscribe(ctx, sk.ID, two.ID, a.ID))
	request := ChatTurnRequest{WorkspaceID: "shop", ConversationID: conv.ID, UserID: "u", Input: "hi"}
	_, err = c.RunTurn(ctx, request, &captureEmitter{})
	must(err)
	if calls != 1 {
		t.Fatal(calls)
	}
	// dev 已切到 v2，但这段会话仍然固定 v1。
	executor := engine.NewExecutor(nil, &pinnedSkillGateway{}).WithAudit(audit.NewService(audit.NewPostgresStore(pg.New(pool))))
	chat := NewService(NewPostgresStore(pool), svc, nil, executor)
	for _, tc := range []struct{ text, source string }{
		{"/refund order", "user"}, {"refund order", "model"},
	} {
		req := request
		req.Input = tc.text
		reply, err := chat.RunTurn(ctx, req, &captureEmitter{})
		must(err)
		if reply.Content != "已记录" {
			t.Fatal("missing final answer")
		}
		var count int
		must(pool.QueryRow(ctx, `SELECT count(*) FROM skill_triggers
			WHERE workspace_id='shop' AND conversation_id=$1 AND skill_name='refund'
			AND skill_version_id=$2 AND source=$3`, conv.ID, one.ID, tc.source).Scan(&count))
		if count != 1 {
			t.Fatalf("want one v1 %s record, got %d", tc.source, count)
		}
	}
	// 仅在隔离测试 schema 中拒绝后续审计写入，聊天仍应正常完成。
	_, err = pool.Exec(ctx, "ALTER TABLE skill_triggers ADD CONSTRAINT block_test_insert CHECK (false) NOT VALID")
	must(err)
	answer, err := chat.RunTurn(ctx, request, &captureEmitter{})
	must(err)
	var n int
	must(pool.QueryRow(ctx, "SELECT count(*) FROM skill_triggers").Scan(&n))
	if n != 2 || answer.Content != "已记录" {
		t.Fatalf("failed audit changed conversation result: rows=%d, answer=%q", n, answer.Content)
	}

	got, err := svc.GetRuntimeSnapshot(ctx, "shop", a.ID, v2.ID)
	must(err)
	if got.MaxSteps != 6 {
		t.Fatalf("v2 default max_steps = %d, want 6", got.MaxSteps)
	}
	if !got.AllowNetwork || len(got.Skills) != 1 || got.Skills[0].Body != "new-v2-body" {
		t.Fatal(got)
	}
	encoded, err := json.Marshal(got)
	must(err)
	if strings.Contains(string(encoded), "new-v2-body") {
		t.Fatal("body serialized")
	}
	t.Log("old conversation v1, dev v2, subscribed v2, explicit false and default true, no body in JSON")
	other := agent.NewService(agents, nil, nil)
	if _, err = other.GetRuntimeSnapshot(ctx, "shop", a.ID, v.ID); err == nil {
		t.Fatal("missing resolver")
	}
	legacy := &domain.AgentVersion{ID: uuid.NewString(), AgentID: a.ID, SnapshotJSON: "{}"}
	must(agents.AppendAgentVersion(ctx, "shop", legacy))
	prev, err := other.GetRuntimeSnapshot(ctx, "shop", a.ID, legacy.ID)
	must(err)
	if !prev.AllowNetwork || len(prev.Skills) != 0 {
		t.Fatal(prev)
	}
	// Only mutate the pinned skill in the isolated test schema.
	for _, statement := range []string{
		"UPDATE skill_versions SET status='draft' WHERE id=$1",
		"UPDATE skills SET workspace_id='elsewhere' WHERE id=(SELECT skill_id FROM skill_versions WHERE id=$1)",
		"DELETE FROM skill_versions WHERE id=$1",
	} {
		_, err = pool.Exec(ctx, statement, one.ID)
		must(err)
		if _, err = c.RunTurn(ctx, request, &captureEmitter{}); err == nil || calls != 1 {
			t.Fatalf("unexpected execution: %s", statement)
		}
		if _, err := svc.GetRuntimeSnapshot(ctx, "shop", a.ID, v.ID); err == nil {
			t.Fatal(statement)
		}
		_, err = pool.Exec(ctx, "UPDATE skill_versions SET status='published' WHERE id=$1", one.ID)
		must(err)
		_, err = pool.Exec(ctx, "UPDATE skills SET workspace_id='shop' WHERE id=$1", sk.ID)
		must(err)
	}
	t.Log("legacy, no resolver, draft, other workspace, deleted version")
}
