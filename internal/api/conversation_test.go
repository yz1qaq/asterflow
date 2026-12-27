package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/yz1qaq/asterflow/internal/domain"
	"github.com/yz1qaq/asterflow/internal/platform/agent"
	"github.com/yz1qaq/asterflow/internal/platform/conversation"
	"github.com/yz1qaq/asterflow/internal/platform/iam"
	"github.com/yz1qaq/asterflow/internal/platform/modelconfig"
	"github.com/yz1qaq/asterflow/internal/platform/prompt"
)

func TestConversationHTTP(t *testing.T) {
	pool := newUserHTTPTestPool(t)
	ctx := context.Background()
	for _, migration := range []string{"000009_agents.up.sql", "000010_conversations.up.sql"} {
		script, err := os.ReadFile("../../migrations/" + migration)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(script)); err != nil {
			t.Fatal(err)
		}
	}

	identities := iam.NewService(iam.NewPostgresStore(pool), []byte("conversation-http-fixture-key-32-bytes"))
	createUser := func(email, name string) *domain.User {
		t.Helper()
		user, err := identities.CreateUser(ctx, email, "fixture-password123", name)
		if err != nil {
			t.Fatal(err)
		}
		return user
	}
	owner := createUser("owner@conv.test", "Owner")
	member := createUser("member@conv.test", "Member")
	other := createUser("other@conv.test", "Other")
	viewer := createUser("viewer@conv.test", "Viewer")
	makeSpace := func(name string) string {
		t.Helper()
		ws, err := identities.CreateWorkspaceForUser(ctx, owner.ID, name, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		return ws.ID
	}
	a, b := makeSpace("A"), makeSpace("B")
	for _, role := range []struct {
		user *domain.User
		role string
	}{{member, iam.WorkspaceRoleMember}, {other, iam.WorkspaceRoleMember}, {viewer, iam.WorkspaceRoleViewer}} {
		if _, err := identities.UpsertWorkspaceMember(ctx, owner.ID, a, role.user.ID, role.role); err != nil {
			t.Fatal(err)
		}
	}
	tokenFor := func(email string) string {
		t.Helper()
		res, err := identities.Login(ctx, iam.LoginRequest{Email: email, Password: "fixture-password123"})
		if err != nil {
			t.Fatal(err)
		}
		return res.Token
	}
	ownerToken, memberToken, otherToken, viewerToken := tokenFor(owner.Email), tokenFor(member.Email), tokenFor(other.Email), tokenFor(viewer.Email)

	models := modelconfig.NewService(modelconfig.NewPostgresStore(pool), nil)
	prompts := prompt.NewService(prompt.NewPostgresStore(pool), models)
	agents := agent.NewService(agent.NewPostgresStore(pool), prompts, models)
	conversations := conversation.NewService(conversation.NewPostgresStore(pool), agents, nil, nil)
	server := httptest.NewServer(NewRouter(pool, identities, models, prompts, Services{Agent: agents, Conversation: conversations}))
	defer server.Close()

	call := func(method, path, body, token, space string, want int) []byte {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if space != "" {
			req.Header.Set("X-Workspace-ID", space)
		}
		res, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		got, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want {
			t.Fatalf("%s %s: status=%d want=%d err=%v body=%s", method, path, res.StatusCode, want, err, got)
		}
		return got
	}
	marshal := func(v any) string {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}

	var createdAgent struct {
		Agent   domain.Agent        `json:"agent"`
		Version domain.AgentVersion `json:"version"`
	}
	if err := json.Unmarshal(call("POST", "/api/v1/agents", marshal(map[string]any{
		"name": "Support", "system_prompt": "hi",
	}), ownerToken, a, http.StatusCreated), &createdAgent); err != nil {
		t.Fatal(err)
	}
	agentID, versionID := createdAgent.Agent.ID, createdAgent.Version.ID

	base := "/api/v1/conversations"
	call("POST", base, marshal(map[string]any{"agent_id": agentID, "agent_version_id": versionID}), viewerToken, a, http.StatusForbidden)
	call("POST", base, marshal(map[string]any{"agent_id": agentID, "agent_version_id": uuid.NewString()}), memberToken, a, http.StatusNotFound)
	call("POST", base, marshal(map[string]any{"agent_id": agentID, "agent_version_id": versionID}), memberToken, b, http.StatusForbidden)

	var created domain.Conversation
	if err := json.Unmarshal(call("POST", base, marshal(map[string]any{
		"agent_id": agentID, "agent_version_id": versionID, "classification": "internal",
	}), memberToken, a, http.StatusCreated), &created); err != nil {
		t.Fatal(err)
	}
	if created.UserID != member.ID || created.AgentVersionID != versionID || created.Status != "active" {
		t.Fatalf("created = %+v", created)
	}

	listOf := func(token string, want int) []domain.Conversation {
		t.Helper()
		var items []domain.Conversation
		if err := json.Unmarshal(call("GET", base, "", token, a, want), &items); err != nil {
			t.Fatal(err)
		}
		return items
	}
	if items := listOf(memberToken, http.StatusOK); len(items) != 1 || items[0].ID != created.ID {
		t.Fatalf("member list = %+v", items)
	}
	if items := listOf(otherToken, http.StatusOK); len(items) != 0 {
		t.Fatalf("other member must not see the conversation: %+v", items)
	}
	if items := listOf(ownerToken, http.StatusOK); len(items) != 1 {
		t.Fatalf("owner list = %+v", items)
	}

	var detail struct {
		Conversation domain.Conversation `json:"conversation"`
		Messages     []domain.Message    `json:"messages"`
	}
	if err := json.Unmarshal(call("GET", base+"/"+created.ID, "", memberToken, a, http.StatusOK), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Conversation.ID != created.ID || detail.Messages == nil {
		t.Fatalf("detail = %+v", detail)
	}
	call("GET", base+"/"+created.ID, "", otherToken, a, http.StatusNotFound)
	call("GET", base+"/"+created.ID, "", ownerToken, a, http.StatusOK)
	call("GET", base+"/"+created.ID, "", ownerToken, b, http.StatusNotFound)
	call("GET", base+"/invalid", "", memberToken, a, http.StatusBadRequest)

	path := base + "/" + created.ID
	call("DELETE", path, "", "", a, http.StatusUnauthorized)
	call("DELETE", path, "", viewerToken, a, http.StatusForbidden)
	call("DELETE", path, "", otherToken, a, http.StatusNotFound)
	call("DELETE", path, "", ownerToken, a, http.StatusNotFound)
	call("DELETE", path, "", ownerToken, b, http.StatusNotFound)
	call("DELETE", base+"/invalid", "", memberToken, a, http.StatusBadRequest)

	store := conversation.NewPostgresStore(pool)
	token, _, err := store.ClaimTurn(ctx, a, created.ID, 60)
	if err != nil {
		t.Fatal(err)
	}
	messageID, callID := uuid.NewString(), uuid.NewString()
	// 模型回放要保留技能内容，但会话详情只公开业务工具。
	skillID, orderID := "load-skill", "read-order"
	const private = "internal-skill-body"
	err = store.CommitTurn(ctx, a, created.ID, token, []*domain.Message{
		{ID: messageID, ConversationID: created.ID, Role: "assistant", ToolCalls: []domain.ToolCall{
			{ID: uuid.NewString(), ProviderCallID: skillID, Name: "skill", Args: `{"skill":"refund"}`, Result: private},
			{ID: callID, ProviderCallID: orderID, Name: "get_order", Args: "{}", Result: "shipped"},
		}},
		{ID: uuid.NewString(), ConversationID: created.ID, Role: "tool", ToolCallID: &orderID, Content: "shipped"},
		{ID: uuid.NewString(), ConversationID: created.ID, Role: "tool", ToolCallID: &skillID, Content: private},
	}, "active", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, reader := range []string{memberToken, ownerToken} {
		raw := call("GET", path, "", reader, a, http.StatusOK)
		if err := json.Unmarshal(raw, &detail); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), private) || len(detail.Messages) != 2 ||
			len(detail.Messages[0].ToolCalls) != 1 || detail.Messages[0].ToolCalls[0].Name != "get_order" ||
			detail.Messages[1].Content != "shipped" {
			t.Fatal("conversation detail must omit internal skill input and output and preserve the business tool")
		}
	}
	stored, err := store.ListMessages(ctx, a, created.ID)
	if err != nil || len(stored) != 3 || len(stored[0].ToolCalls) != 2 ||
		stored[0].ToolCalls[0].Result != private || stored[2].Content != private {
		t.Fatalf("model replay lost skill data: %v", err)
	}
	if _, _, err := store.ClaimTurn(ctx, a, created.ID, 60); err != nil {
		t.Fatal(err)
	}
	call("DELETE", path, "", memberToken, a, http.StatusConflict)
	call("GET", path, "", memberToken, a, http.StatusOK)

	// A worker can disappear without clearing its lease. An expired lease
	// should not block cleanup of the conversation.
	_, err = pool.Exec(ctx,
		"UPDATE conversations SET turn_lease_until = clock_timestamp() - interval '1 second' WHERE id = $1",
		created.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := call("DELETE", path, "", memberToken, a, http.StatusNoContent); len(got) != 0 {
		t.Fatalf("204 response has a body: %s", got)
	}
	call("DELETE", path, "", memberToken, a, http.StatusNotFound)
	call("GET", path, "", ownerToken, a, http.StatusNotFound)
	if rows := listOf(memberToken, http.StatusOK); len(rows) != 0 {
		t.Fatalf("deleted conversation is still listed: %+v", rows)
	}
	var messages, toolCalls int
	if err := pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM messages WHERE id = $1), (SELECT count(*) FROM tool_calls WHERE id = $2)
	`, messageID, callID).Scan(&messages, &toolCalls); err != nil {
		t.Fatal(err)
	}
	if messages != 0 || toolCalls != 0 {
		t.Fatalf("delete left related records: %d messages, %d tool calls", messages, toolCalls)
	}

}
