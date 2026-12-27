package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/yz1qaq/asterflow/internal/domain"
	pgstore "github.com/yz1qaq/asterflow/internal/infrastructure/postgres/sqlc"
	"github.com/yz1qaq/asterflow/internal/platform/agent"
	"github.com/yz1qaq/asterflow/internal/platform/conversation"
	"github.com/yz1qaq/asterflow/internal/platform/iam"
	"github.com/yz1qaq/asterflow/internal/platform/modelconfig"
	"github.com/yz1qaq/asterflow/internal/platform/prompt"
	"github.com/yz1qaq/asterflow/internal/platform/skill"
	"github.com/yz1qaq/asterflow/internal/platform/tool"
)

func TestAgentHTTP(t *testing.T) {
	pool := newUserHTTPTestPool(t)
	ctx := context.Background()
	for _, migration := range []string{
		"000003_model_accounts_deployments.up.sql", "000004_model_profiles.up.sql",
		"000005_project_model_bindings.up.sql", "000006_prompt_versions.up.sql",
		"000009_agents.up.sql", "000010_conversations.up.sql", "000011_prompt_draft_deletion.up.sql",
		"000012_tool_registry.up.sql", "000013_tool_test_runs.up.sql",
	} {
		script, err := os.ReadFile("../../migrations/" + migration)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(script)); err != nil {
			t.Fatal(err)
		}
	}

	identities := iam.NewService(iam.NewPostgresStore(pool), []byte("agent-http-fixture-key-at-least-32-bytes"))
	createUser := func(email, name string) *domain.User {
		t.Helper()
		user, err := identities.CreateUser(ctx, email, "fixture-password123", name)
		if err != nil {
			t.Fatal(err)
		}
		return user
	}
	owner := createUser("owner@agent.test", "Owner")
	viewer := createUser("viewer@agent.test", "Viewer")
	editor := createUser("editor@agent.test", "Editor")
	makeSpace := func(name string) string {
		t.Helper()
		ws, err := identities.CreateWorkspaceForUser(ctx, owner.ID, name, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		return ws.ID
	}
	a, b := makeSpace("A"), makeSpace("B")
	if _, err := identities.UpsertWorkspaceMember(ctx, owner.ID, a, viewer.ID, iam.WorkspaceRoleViewer); err != nil {
		t.Fatal(err)
	}
	if _, err := identities.UpsertWorkspaceMember(ctx, owner.ID, a, editor.ID, iam.WorkspaceRoleEditor); err != nil {
		t.Fatal(err)
	}
	tokenFor := func(email string) string {
		t.Helper()
		res, err := identities.Login(ctx, iam.LoginRequest{Email: email, Password: "fixture-password123"})
		if err != nil {
			t.Fatal(err)
		}
		return res.Token
	}
	ownToken, viewerToken, editorToken := tokenFor(owner.Email), tokenFor(viewer.Email), tokenFor(editor.Email)

	models := modelconfig.NewService(modelconfig.NewPostgresStore(pool), nil)
	prompts := prompt.NewService(prompt.NewPostgresStore(pool), models)
	agents := agent.NewService(agent.NewPostgresStore(pool), prompts, models)
	tools := tool.NewService(tool.NewPostgresStore(pool))
	tools.ConfigureSecurity(nil, tool.NewEndpointPolicy(nil, false))
	agents.ConfigureToolResolver(tools)
	conversationStore := conversation.NewPostgresStore(pool)
	conversations := conversation.NewService(conversationStore, agents, prompts, nil)
	server := httptest.NewServer(NewRouter(pool, identities, models, prompts, Services{Agent: agents, Conversation: conversations}))
	defer server.Close()

	callAs := func(t *testing.T, method, path, body, token, space string, want int) []byte {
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
	call := func(method, path, body, token, space string, want int) []byte {
		t.Helper()
		return callAs(t, method, path, body, token, space, want)
	}
	marshal := func(v any) string {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}

	var createdPrompt struct {
		Prompt  prompt.Prompt        `json:"prompt"`
		Version prompt.PromptVersion `json:"version"`
	}
	if err := json.Unmarshal(call("POST", "/api/v1/prompts", marshal(map[string]any{
		"name": "Support", "template": "你是一个客服 {{.order_id}}",
	}), ownToken, a, http.StatusCreated), &createdPrompt); err != nil {
		t.Fatal(err)
	}

	base := "/api/v1/agents"
	call("POST", base, marshal(map[string]any{
		"name": "literal and pinned", "system_prompt": "hi", "system_prompt_version_id": createdPrompt.Version.ID,
	}), ownToken, a, http.StatusBadRequest)
	call("POST", base, marshal(map[string]any{
		"name": "bad ref", "system_prompt_version_id": uuid.NewString(),
	}), ownToken, a, http.StatusNotFound)
	call("POST", base, marshal(map[string]any{"name": "Chatty"}), viewerToken, a, http.StatusForbidden)

	zero := float32(0)
	var created struct {
		Agent   domain.Agent        `json:"agent"`
		Version domain.AgentVersion `json:"version"`
	}
	if err := json.Unmarshal(call("POST", base, marshal(map[string]any{
		"name": "Support Agent", "description": "d", "template": "customer_support", "max_steps": 3,
		"system_prompt_version_id": createdPrompt.Version.ID,
		"prompt_env":               "dev",
		"generation_config":        map[string]any{"temperature": zero},
	}), ownToken, a, http.StatusCreated), &created); err != nil {
		t.Fatal(err)
	}
	if created.Version.Version != 1 || created.Agent.WorkspaceID != a || created.Version.AgentID != created.Agent.ID {
		t.Fatalf("created = %+v", created)
	}
	checkSteps := func(v domain.AgentVersion, want int) {
		t.Helper()
		var snapshot domain.AgentSnapshot
		if err := json.Unmarshal([]byte(v.SnapshotJSON), &snapshot); err != nil || snapshot.MaxSteps != want {
			t.Fatalf("v%d snapshot steps=%d, want %d, err=%v", v.Version, snapshot.MaxSteps, want, err)
		}
	}
	checkSteps(created.Version, 3)
	if !strings.Contains(created.Version.SnapshotJSON, createdPrompt.Version.ID) || !strings.Contains(created.Version.SnapshotJSON, `"temperature":0`) {
		t.Fatalf("snapshot = %s", created.Version.SnapshotJSON)
	}

	var list []domain.Agent
	if err := json.Unmarshal(call("GET", base, "", viewerToken, a, http.StatusOK), &list); err != nil || len(list) != 1 || list[0].ID != created.Agent.ID {
		t.Fatalf("list = %+v, %v", list, err)
	}
	var fetched domain.Agent
	if err := json.Unmarshal(call("GET", base+"/"+created.Agent.ID, "", ownToken, a, http.StatusOK), &fetched); err != nil || fetched.Name != "Support Agent" || fetched.Description != "d" || fetched.Template != "customer_support" {
		t.Fatalf("get = %+v, %v", fetched, err)
	}
	call("GET", base+"/"+created.Agent.ID, "", ownToken, b, http.StatusNotFound)
	call("GET", base+"/invalid", "", ownToken, a, http.StatusBadRequest)

	var v2 domain.AgentVersion
	if err := json.Unmarshal(call("POST", base+"/"+created.Agent.ID+"/versions", marshal(map[string]any{
		"system_prompt": "you are concise", "max_steps": 2,
	}), ownToken, a, http.StatusCreated), &v2); err != nil || v2.Version != 2 {
		t.Fatalf("append = %+v, %v", v2, err)
	}
	checkSteps(v2, 2)
	call("POST", base+"/"+created.Agent.ID+"/versions", marshal(map[string]any{"system_prompt": "x"}), viewerToken, a, http.StatusForbidden)
	if err := json.Unmarshal(call("GET", base+"/"+created.Agent.ID+"/versions", "", viewerToken, a, http.StatusOK), &[]domain.AgentVersion{}); err != nil {
		t.Fatal(err)
	}

	var envs []agent.EnvBinding
	if err := json.Unmarshal(call("GET", base+"/"+created.Agent.ID+"/envs", "", viewerToken, a, http.StatusOK), &envs); err != nil || len(envs) != 1 || envs[0].Env != "dev" || envs[0].VersionID != created.Version.ID {
		t.Fatalf("envs = %+v, %v", envs, err)
	}
	call("POST", base+"/"+created.Agent.ID+"/promote", marshal(map[string]any{
		"env": "dev", "version_id": v2.ID,
	}), viewerToken, a, http.StatusForbidden)
	call("POST", base+"/"+created.Agent.ID+"/promote", marshal(map[string]any{
		"env": "dev", "version_id": "v2",
	}), ownToken, a, http.StatusBadRequest)
	if raw := call("POST", base+"/"+created.Agent.ID+"/promote", marshal(map[string]any{
		"env": "dev", "version_id": v2.ID,
	}), ownToken, a, http.StatusOK); string(raw) != `{"status":"promoted"}` {
		t.Fatalf("promote response = %s", raw)
	}
	envs = nil
	if err := json.Unmarshal(call("GET", base+"/"+created.Agent.ID+"/envs", "", ownToken, a, http.StatusOK), &envs); err != nil || len(envs) != 1 || envs[0].VersionID != v2.ID {
		t.Fatalf("promoted envs = %+v, %v", envs, err)
	}
	call("POST", base+"/"+created.Agent.ID+"/promote", marshal(map[string]any{
		"env": "dev", "version_id": v2.ID,
	}), ownToken, b, http.StatusNotFound)

	target := base + "/" + created.Agent.ID
	call("DELETE", target, "", "", a, http.StatusUnauthorized)
	call("DELETE", target, "", viewerToken, a, http.StatusForbidden)
	call("DELETE", target, "", editorToken, a, http.StatusForbidden)
	call("DELETE", target, "", ownToken, b, http.StatusNotFound)
	call("DELETE", base+"/invalid", "", ownToken, a, http.StatusBadRequest)

	newConversation := func(agentID, versionID, token string) domain.Conversation {
		t.Helper()
		var conv domain.Conversation
		err := json.Unmarshal(call("POST", "/api/v1/conversations", marshal(map[string]string{
			"agent_id": agentID, "agent_version_id": versionID,
		}), token, a, http.StatusCreated), &conv)
		if err != nil {
			t.Fatal(err)
		}
		return conv
	}
	firstTurn := newConversation(created.Agent.ID, created.Version.ID, ownToken)
	secondTurn := newConversation(created.Agent.ID, v2.ID, editorToken)

	var other struct {
		Agent   domain.Agent
		Version domain.AgentVersion
	}
	if err := json.Unmarshal(call("POST", base, `{"name":"Unrelated Agent"}`, ownToken, a, http.StatusCreated), &other); err != nil {
		t.Fatal(err)
	}
	keep := newConversation(other.Agent.ID, other.Version.ID, ownToken)

	token, _, err := conversationStore.ClaimTurn(ctx, a, firstTurn.ID, 60)
	if err != nil {
		t.Fatal(err)
	}
	messageID, toolCallID := uuid.NewString(), uuid.NewString()
	if err := conversationStore.CommitTurn(ctx, a, firstTurn.ID, token, []*domain.Message{{
		ID: messageID, ConversationID: firstTurn.ID, Role: "assistant",
		ToolCalls: []domain.ToolCall{{ID: toolCallID, Args: "{}"}},
	}}, "active", nil); err != nil {
		t.Fatal(err)
	}
	busyToken, _, err := conversationStore.ClaimTurn(ctx, a, secondTurn.ID, 60)
	if err != nil {
		t.Fatal(err)
	}
	call("DELETE", target, "", ownToken, a, http.StatusConflict)
	call("GET", target, "", ownToken, a, http.StatusOK)
	call("GET", "/api/v1/conversations/"+firstTurn.ID, "", ownToken, a, http.StatusOK)
	call("GET", "/api/v1/conversations/"+secondTurn.ID, "", editorToken, a, http.StatusOK)
	if err := conversationStore.ReleaseTurn(ctx, a, secondTurn.ID, busyToken, "active"); err != nil {
		t.Fatal(err)
	}
	if body := call("DELETE", target, "", ownToken, a, http.StatusNoContent); len(body) != 0 {
		t.Fatalf("expected an empty success response: %s", body)
	}
	call("DELETE", target, "", ownToken, a, http.StatusNotFound)
	call("GET", target+"/versions", "", ownToken, a, http.StatusNotFound)
	call("GET", target+"/envs", "", ownToken, a, http.StatusNotFound)
	call("GET", "/api/v1/conversations/"+firstTurn.ID, "", ownToken, a, http.StatusNotFound)
	call("GET", "/api/v1/conversations/"+secondTurn.ID, "", editorToken, a, http.StatusNotFound)
	call("GET", "/api/v1/conversations/"+keep.ID, "", ownToken, a, http.StatusOK)
	call("GET", base+"/"+other.Agent.ID, "", ownToken, a, http.StatusOK)
	var removedCount, remainingPrompt int
	if err := pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM agent_versions WHERE agent_id = $1)
		     + (SELECT count(*) FROM agent_envs WHERE agent_id = $1)
		     + (SELECT count(*) FROM conversations WHERE agent_id = $1)
		     + (SELECT count(*) FROM messages WHERE id = $2)
		     + (SELECT count(*) FROM tool_calls WHERE id = $3),
		       (SELECT count(*) FROM prompt_versions WHERE id = $4)
	`, created.Agent.ID, messageID, toolCallID, createdPrompt.Version.ID).Scan(&removedCount, &remainingPrompt); err != nil {
		t.Fatal(err)
	}
	if removedCount != 0 || remainingPrompt != 1 {
		t.Fatalf("deletion left %d dependent rows; shared prompt count = %d", removedCount, remainingPrompt)
	}
	t.Run("pin published tool versions", func(t *testing.T) {
		item, err := tools.CreateTool(ctx, tool.CreateToolRequest{
			WorkspaceID: a, CreatedBy: owner.ID, Name: "get_order", SourceType: "internal_sdk",
			EndpointConfig: `{"sdk_name":"fixture-orders"}`,
		})
		if err != nil {
			t.Fatal(err)
		}
		toolStore := tool.NewPostgresStore(pool)
		first, err := toolStore.GetToolCurrentVersion(ctx, item.ID)
		if err != nil {
			t.Fatal(err)
		}
		authored := map[string]any{"name": "Agent with a bound tool", "tool_ids": []string{item.ID}}
		callAs(t, "POST", base, marshal(authored), ownToken, a, http.StatusBadRequest)
		callAs(t, "POST", base, marshal(authored), ownToken, b, http.StatusNotFound)
		callAs(t, "POST", base, marshal(map[string]any{"name": "Malformed tool ID", "tool_ids": []string{"bad-id"}}),
			ownToken, a, http.StatusBadRequest)

		publish := func(id string) {
			t.Helper()
			if _, err := tools.RecordTestRun(ctx, a, item.ID, id, "{}", "fixture", 1, nil); err != nil {
				t.Fatal(err)
			}
			if err := tools.PublishToolVersion(ctx, a, item.ID, id); err != nil {
				t.Fatal(err)
			}
		}
		publish(first.ID)
		second, err := tools.CreateToolVersion(ctx, a, item.ID, tool.CreateToolVersionRequest{})
		if err != nil {
			t.Fatal(err)
		}
		authored["tool_ids"] = []string{item.ID, " " + strings.ToUpper(item.ID) + " "}
		var saved struct {
			Agent   domain.Agent        `json:"agent"`
			Version domain.AgentVersion `json:"version"`
		}
		if err := json.Unmarshal(callAs(t, "POST", base, marshal(authored), ownToken, a, http.StatusCreated), &saved); err != nil {
			t.Fatal(err)
		}
		expect := func(raw, expectedVersionID string) {
			t.Helper()
			var snap domain.AgentSnapshot
			if err := json.Unmarshal([]byte(raw), &snap); err != nil ||
				len(snap.ToolIDs) != 1 || snap.ToolIDs[0] != item.ID ||
				len(snap.ToolVersionIDs) != 1 || snap.ToolVersionIDs[0] != expectedVersionID {
				t.Fatalf("unexpected pinned snapshot: %+v (%v)", snap, err)
			}
		}
		expect(saved.Version.SnapshotJSON, first.ID)

		publish(second.ID)
		var next domain.AgentVersion
		path := base + "/" + saved.Agent.ID + "/versions"
		if err := json.Unmarshal(callAs(t, "POST", path, marshal(map[string]any{"tool_ids": authored["tool_ids"]}), ownToken, a, http.StatusCreated), &next); err != nil {
			t.Fatal(err)
		}
		expect(next.SnapshotJSON, second.ID)

		var persisted []domain.AgentVersion
		if err := json.Unmarshal(callAs(t, "GET", path, "", viewerToken, a, http.StatusOK), &persisted); err != nil || len(persisted) != 2 {
			t.Fatalf("load pinned snapshots: %v", err)
		}
		expect(persisted[0].SnapshotJSON, second.ID)
		expect(persisted[1].SnapshotJSON, first.ID)
	})
}

// 仅模拟锁内发现 dev 已变化，实际并发和回滚在 Agent 存储测试中覆盖。
type changedDevStore struct{ agent.Store }

func (changedDevStore) AppendAgentVersionAndBindDev(context.Context, string, string, *domain.AgentVersion) error {
	return agent.ErrAgentDevChanged
}

func TestSkillSubscribeHTTP(t *testing.T) {
	ctx, pool := t.Context(), newUserHTTPTestPool(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(sql string) {
		t.Helper()
		_, err := pool.Exec(ctx, sql)
		must(err)
	}
	for _, name := range []string{"000009_agents", "000017_skills", "000018_skill_subscription_unique"} {
		raw, err := os.ReadFile("../../migrations/" + name + ".up.sql")
		must(err)
		exec(string(raw))
	}
	identities := iam.NewService(iam.NewPostgresStore(pool), []byte("subscribe-http-fixture-key-at-least-32-bytes"))
	login := func(name string) *iam.LoginResponse {
		t.Helper()
		req := iam.LoginRequest{Email: name + "@subscribe.test", Password: "fixture-password123"}
		_, err := identities.CreateUser(ctx, req.Email, req.Password, name)
		must(err)
		session, err := identities.Login(ctx, req)
		must(err)
		return session
	}
	owner, viewer := login("owner"), login("viewer")
	ws, err := identities.CreateWorkspaceForUser(ctx, owner.User.ID, "Shop", "", nil)
	must(err)
	other, err := identities.CreateWorkspaceForUser(ctx, owner.User.ID, "Other", "", nil)
	must(err)
	_, err = identities.UpsertWorkspaceMember(ctx, owner.User.ID, ws.ID, viewer.User.ID, iam.WorkspaceRoleViewer)
	must(err)

	skills := skill.NewService(skill.NewPostgresStore(pgstore.New(pool)), nil)
	agents := agent.NewService(agent.NewPostgresStore(pool), nil, nil)
	agents.ConfigureSkillResolver(skills)
	router := NewRouter(pool, identities, nil, nil, Services{Agent: agents, Skill: skills})
	a, initial, err := agents.CreateAgent(ctx, agent.CreateAgentRequest{WorkspaceID: ws.ID, CreatedBy: owner.User.ID, Name: "Support"})
	must(err)
	create := func(name string) *domain.SkillVersion {
		t.Helper()
		_, v, err := skills.CreateSkill(ctx, skill.CreateSkillRequest{
			WorkspaceID: ws.ID, CreatedBy: owner.User.ID,
			SkillMD: "---\nname: " + name + "\ndescription: example\n---\nbody",
		})
		must(err)
		return v
	}
	order, refund := create("order"), create("refund")
	body := func(agentID, versionID string) string {
		return `{"agent_id":"` + agentID + `","version_id":"` + versionID + `"}`
	}
	post := func(token, workspace, skillID, payload string, want int) string {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/skills/"+skillID+"/subscribe", strings.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Workspace-ID", workspace)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("subscribe %s: status=%d want=%d body=%s", payload, rec.Code, want, rec.Body)
		}
		if want == http.StatusConflict || want == http.StatusInternalServerError {
			var failure struct {
				Code      string `json:"code"`
				VersionID string `json:"agent_version_id"`
			}
			must(json.Unmarshal(rec.Body.Bytes(), &failure))
			if (want == 409 && failure.Code != "agent_dev_changed") ||
				(want == 500 && failure.Code != "skill_subscription_save_failed") {
				t.Fatalf("unexpected error response: %s", rec.Body)
			}
			return failure.VersionID
		}
		if want != http.StatusOK {
			return ""
		}
		var got struct {
			Status  string              `json:"status"`
			Version domain.AgentVersion `json:"agent_version"`
		}
		must(json.Unmarshal(rec.Body.Bytes(), &got))
		if got.Status != "subscribed" || got.Version.AgentID != a.ID || got.Version.CreatedBy != owner.User.ID {
			t.Fatalf("subscribe response: %+v", got)
		}
		return got.Version.ID
	}
	check := func(wantSubs int, pinned ...string) string {
		t.Helper()
		dev, err := agents.GetEnvBinding(ctx, ws.ID, a.ID, "dev")
		must(err)
		versions, err := agents.ListVersions(ctx, ws.ID, a.ID)
		must(err)
		if len(versions) != 1+len(pinned) || versions[0].ID != dev.VersionID {
			t.Fatalf("dev=%s, versions=%d, want %d", dev.VersionID, len(versions), 1+len(pinned))
		}
		var snapshot domain.AgentSnapshot
		must(json.Unmarshal([]byte(versions[0].SnapshotJSON), &snapshot))
		if !slices.Equal(snapshot.SkillVersionIDs, pinned) {
			t.Fatalf("dev skills=%v, want %v", snapshot.SkillVersionIDs, pinned)
		}
		var total, matched int
		must(pool.QueryRow(ctx, `
			SELECT count(*), count(*) FILTER (WHERE s.agent_id=$1 AND s.workspace_id=$2 AND v.skill_id=s.skill_id
				AND s.version_id::text = ANY($3::text[]))
			FROM skill_subscriptions s JOIN skill_versions v ON v.id=s.version_id
		`, a.ID, ws.ID, pinned[:wantSubs]).Scan(&total, &matched))
		if total != wantSubs || matched != wantSubs {
			t.Fatalf("subscriptions=%d, matching=%d, want %d", total, matched, wantSubs)
		}
		return dev.VersionID
	}

	payload := body(a.ID, order.ID)
	post(owner.Token, ws.ID, order.SkillID, payload, 400)
	must(skills.Publish(ctx, order.ID))
	post(owner.Token, ws.ID, order.SkillID, "{", 400)
	post(owner.Token, ws.ID, order.SkillID, body("bad-id", order.ID), 400)
	post(owner.Token, ws.ID, order.SkillID, body(uuid.NewString(), order.ID), 404)
	post(owner.Token, ws.ID, refund.SkillID, payload, 404)
	post(owner.Token, other.ID, order.SkillID, payload, 404)
	post(viewer.Token, ws.ID, order.SkillID, payload, 403)
	post("", ws.ID, order.SkillID, payload, 401)
	post(owner.Token, "", order.SkillID, payload, 400)
	otherAgent, _, err := agents.CreateAgent(ctx, agent.CreateAgentRequest{WorkspaceID: other.ID, Name: "Other", CreatedBy: owner.User.ID})
	must(err)
	post(owner.Token, ws.ID, order.SkillID, body(otherAgent.ID, order.ID), 404)

	conflict := agent.NewService(changedDevStore{agent.NewPostgresStore(pool)}, nil, nil)
	conflict.ConfigureSkillResolver(skills)
	mainRouter := router
	router = NewRouter(pool, identities, nil, nil, Services{Agent: conflict, Skill: skills})
	post(owner.Token, ws.ID, order.SkillID, payload, 409)
	router = mainRouter
	if check(0) != initial.ID {
		t.Fatal("rejected request moved dev")
	}

	v2 := post(owner.Token, ws.ID, order.SkillID, payload, 200)
	upper := body(strings.ToUpper(a.ID), strings.ToUpper(order.ID))
	retry := post(owner.Token, ws.ID, strings.ToUpper(order.SkillID), upper, 200)
	if check(1, order.ID) != v2 || retry != v2 {
		t.Fatal("retry did not return the same dev version")
	}

	// 只让最后的订阅写入失败。重试必须补齐订阅，不能再次推进 dev。
	must(skills.Publish(ctx, refund.ID))
	exec("ALTER TABLE skill_subscriptions ADD CONSTRAINT reject_insert CHECK (false) NOT VALID")
	refundBody := body(strings.ToUpper(a.ID), refund.ID)
	partial := post(owner.Token, ws.ID, refund.SkillID, refundBody, 500)
	v3 := check(1, order.ID, refund.ID)
	if partial != v3 {
		t.Fatal("partial failure did not identify committed Agent version")
	}
	exec("ALTER TABLE skill_subscriptions DROP CONSTRAINT reject_insert")
	recovered := post(owner.Token, ws.ID, refund.SkillID, refundBody, 200)
	if check(2, order.ID, refund.ID) != v3 || recovered != v3 {
		t.Fatal("repair should reuse the dev version committed before subscription failed")
	}
}
