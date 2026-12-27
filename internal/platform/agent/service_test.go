package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/yz1qaq/asterflow/internal/domain"
	"github.com/yz1qaq/asterflow/internal/platform/skill"
)

type fakePromptVersions struct {
	allowed map[string]bool
}

type fakeModelVersions struct {
	allowed map[string]bool
}

func (f fakePromptVersions) EnsureVersion(_ context.Context, workspaceID, versionID string) error {
	if f.allowed[workspaceID+"/"+versionID] {
		return nil
	}
	return errors.New("referenced prompt version not visible")
}

func (f fakePromptVersions) EnsurePrompt(_ context.Context, workspaceID, promptID string) error {
	if f.allowed[workspaceID+"/"+promptID] {
		return nil
	}
	return errors.New("referenced prompt not visible")
}

func (f fakeModelVersions) ValidateProfileVersion(_ context.Context, workspaceID, versionID string) error {
	if f.allowed[workspaceID+"/"+versionID] {
		return nil
	}
	return errors.New("referenced model profile version not visible")
}

func TestAgentServiceSnapshotAndPublish(t *testing.T) {
	pool := newAgentTestPool(t)
	ctx := context.Background()
	store := NewPostgresStore(pool)
	prompts := fakePromptVersions{allowed: map[string]bool{"space-a/p1": true}}
	models := fakeModelVersions{allowed: map[string]bool{"space-a/m1": true}}
	s := NewService(store, prompts, models)

	temperature := float32(0)
	agent, version, err := s.CreateAgent(ctx, CreateAgentRequest{
		WorkspaceID: " space-a ", CreatedBy: "owner", Name: " Support ", Description: "d", Template: "customer_support",
		VersionInput: VersionInput{
			SystemPromptVersionID: "p1", ModelProfileVersionID: "m1",
			GenerationConfig: domain.GenerationConfig{Temperature: &temperature},
		},
	})
	if err != nil || agent.Name != "Support" || agent.WorkspaceID != "space-a" || version.Version != 1 {
		t.Fatalf("create = %+v %+v, %v", agent, version, err)
	}
	var snapshot domain.AgentSnapshot
	if err := json.Unmarshal([]byte(version.SnapshotJSON), &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.ID != agent.ID || snapshot.SystemPromptVersionID != "p1" || snapshot.ModelProfileVersionID != "m1" ||
		snapshot.PromptEnv != "dev" || snapshot.GenerationConfig.Temperature == nil || *snapshot.GenerationConfig.Temperature != 0 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	binding, err := s.GetEnvBinding(ctx, "space-a", agent.ID, "dev")
	if err != nil || binding.VersionID != version.ID {
		t.Fatalf("dev binding = %+v, %v", binding, err)
	}

	for _, tc := range []struct {
		name string
		svc  *Service
		req  CreateAgentRequest
	}{
		{"blank name", s, CreateAgentRequest{WorkspaceID: "space-a", Name: " "}},
		{"literal and pinned", s, CreateAgentRequest{WorkspaceID: "space-a", Name: "A", VersionInput: VersionInput{SystemPrompt: "x", SystemPromptVersionID: "p1"}}},
		{"unknown prompt version", s, CreateAgentRequest{WorkspaceID: "space-a", Name: "A", VersionInput: VersionInput{SystemPromptVersionID: "p9"}}},
		{"unknown model version", s, CreateAgentRequest{WorkspaceID: "space-a", Name: "A", VersionInput: VersionInput{ModelProfileVersionID: "m9"}}},
		{"no prompt resolver", NewService(store, nil, models), CreateAgentRequest{WorkspaceID: "space-a", Name: "A", VersionInput: VersionInput{SystemPromptVersionID: "p1"}}},
		{"no model resolver", NewService(store, prompts, nil), CreateAgentRequest{WorkspaceID: "space-a", Name: "A", VersionInput: VersionInput{ModelProfileVersionID: "m1"}}},
	} {
		if _, _, err := tc.svc.CreateAgent(ctx, tc.req); err == nil {
			t.Fatalf("%s: invalid create accepted", tc.name)
		}
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM agents").Scan(&count); err != nil || count != 1 {
		t.Fatalf("failed creates must not insert agents: %d, %v", count, err)
	}

	v2, err := s.AppendVersion(ctx, " space-a ", agent.ID, VersionInput{SystemPromptVersionID: "p1", PromptEnv: "staging"}, "editor")
	if err != nil || v2.Version != 2 || v2.CreatedBy != "editor" {
		t.Fatalf("append = %+v, %v", v2, err)
	}
	if err := s.Promote(ctx, "space-a", agent.ID, "dev", v2.ID); err != nil {
		t.Fatal(err)
	}
	envs, err := s.ListEnvBindings(ctx, "space-a", agent.ID)
	if err != nil || len(envs) != 1 || envs[0].Env != "dev" || envs[0].VersionID != v2.ID {
		t.Fatalf("envs = %+v, %v", envs, err)
	}
	if err := s.Promote(ctx, "space-b", agent.ID, "dev", v2.ID); !errors.Is(err, ErrAgentNotFound) {
		t.Fatalf("cross-space promote = %v", err)
	}
	if _, err := s.AppendVersion(ctx, "space-b", agent.ID, VersionInput{}, "editor"); !errors.Is(err, ErrAgentNotFound) {
		t.Fatalf("cross-space append = %v", err)
	}
	if _, err := s.ListVersions(ctx, "space-a", uuid.NewString()); !errors.Is(err, ErrAgentNotFound) {
		t.Fatalf("unknown agent versions = %v", err)
	}
	if err := s.Promote(ctx, "space-a", agent.ID, "dev", "v2"); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("non-uuid version = %v", err)
	}
	versions, err := s.ListVersions(ctx, "space-a", agent.ID)
	if err != nil || len(versions) != 2 || versions[0].Version != 2 {
		t.Fatalf("versions = %+v, %v", versions, err)
	}
	list, err := s.ListAgents(ctx, "space-a")
	if err != nil || len(list) != 1 || list[0].ID != agent.ID {
		t.Fatalf("agents = %+v, %v", list, err)
	}
}

func TestSnapshotNetworkPolicy(t *testing.T) {
	svc := NewService(nil, nil, nil)
	yes, no := true, false
	for _, tc := range []struct {
		name  string
		input *bool
		want  bool
	}{
		{"omitted", nil, true},
		{"allowed", &yes, true},
		{"denied", &no, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := svc.buildSnapshot(t.Context(), "shop", "support", VersionInput{AllowNetwork: tc.input})
			if err != nil {
				t.Fatal(err)
			}
			// 验证实际序列化后的标记，避免 false 被省略后与历史快照混淆。
			var snap domain.AgentSnapshot
			if err := json.Unmarshal([]byte(raw), &snap); err != nil {
				t.Fatal(err)
			}
			if !snap.NetworkPolicySet || snap.AllowNetwork != tc.want {
				t.Fatalf("want explicit policy, allow=%v, snapshot=%s", tc.want, raw)
			}
		})
	}
}

type snapshotResources struct {
	spec    skill.Spec
	toolErr error
	reads   int
}

func (r *snapshotResources) GetSpec(_ context.Context, id string) (*skill.Spec, error) {
	r.reads++
	if id != r.spec.VersionID {
		return nil, skill.ErrSkillNotFound
	}
	return &r.spec, nil
}

func (r *snapshotResources) GetToolMeta(_ context.Context, id string) (*domain.Tool, error) {
	if r.toolErr != nil {
		return nil, r.toolErr
	}
	return &domain.Tool{ID: id, Name: "get_order", WorkspaceID: "shop"}, nil
}

func (*snapshotResources) ResolvePublishedToolVersionID(context.Context, string, string) (string, error) {
	return "order-v1", nil
}

func TestSnapshotSkillBindings(t *testing.T) {
	ctx := t.Context()
	vid := "a0000000-0000-4000-8000-000000000001"
	r := &snapshotResources{spec: skill.Spec{
		VersionID: vid, WorkspaceID: "shop", Name: "triage", Status: "published",
		AllowedTools: []string{"get_order"}, AllowedKBs: []string{"shipping"}, RequiresNetwork: true,
	}}
	svc := NewService(nil, nil, nil)
	svc.ConfigureSkillResolver(r)
	svc.ConfigureToolResolver(r)
	tools, kbs := []string{"order"}, []string{"shipping"}
	ids, err := svc.resolveSnapshotSkills(ctx, "shop", []string{vid, strings.ToUpper(vid), " "}, tools, kbs, true)
	if err != nil || len(ids) != 1 || ids[0] != vid || r.reads != 1 {
		t.Fatalf("pinned IDs %v, reads %d, error %v", ids, r.reads, err)
	}
	for _, tc := range []struct {
		name, id, space, status string
		tools, kbs              []string
		network                 bool
	}{
		{"no tool", vid, "shop", "published", nil, kbs, true},
		{"no KB", vid, "shop", "published", tools, nil, true},
		{"network disabled", vid, "shop", "published", tools, kbs, false},
		{"draft", vid, "shop", "draft", tools, kbs, true},
		{"other space", vid, "other", "published", tools, kbs, true},
		{"invalid", "bad", "shop", "published", tools, kbs, true},
		{"missing", uuid.NewString(), "shop", "published", tools, kbs, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := *r
			fixture.spec.WorkspaceID, fixture.spec.Status = tc.space, tc.status
			s := NewService(nil, nil, nil)
			s.ConfigureSkillResolver(&fixture)
			s.ConfigureToolResolver(&fixture)
			_, err := s.resolveSnapshotSkills(ctx, "shop", []string{tc.id}, tc.tools, tc.kbs, tc.network)
			if !errors.Is(err, ErrInvalidArgument) {
				t.Fatalf("expected invalid argument, got %v", err)
			}
		})
	}

	// 包装错误时既保留工具 ID，也保留原始错误链。
	r.toolErr = errors.New("metadata unavailable")
	_, err = svc.resolveSnapshotSkills(ctx, "shop", []string{vid}, tools, kbs, true)
	if !errors.Is(err, r.toolErr) || !strings.Contains(err.Error(), tools[0]) {
		t.Fatalf("expected tool ID and wrapped cause, got %v", err)
	}
}

func TestSnapshotMaxSteps(t *testing.T) {
	svc := NewService(nil, nil, nil)
	for _, tc := range []struct{ input, want int }{{0, 6}, {-1, 6}, {1, 1}, {8, 8}} {
		raw, err := svc.buildSnapshot(t.Context(), "shop", "support", VersionInput{MaxSteps: tc.input})
		if err != nil {
			t.Fatal(err)
		}
		var snap domain.AgentSnapshot
		if err := json.Unmarshal([]byte(raw), &snap); err != nil {
			t.Fatal(err)
		}
		if snap.MaxSteps != tc.want {
			t.Fatalf("max_steps=%d: want %d, snapshot=%s", tc.input, tc.want, raw)
		}
	}
}

type attachSkills map[string]skill.Spec

func (specs attachSkills) GetSpec(_ context.Context, id string) (*skill.Spec, error) {
	spec, ok := specs[id]
	if !ok {
		return nil, skill.ErrSkillNotFound
	}
	return &spec, nil
}

func TestSnapshotSkillNameConflict(t *testing.T) {
	first, second := uuid.NewString(), uuid.NewString()
	s := NewService(nil, nil, nil)
	s.ConfigureSkillResolver(attachSkills{
		first:  {VersionID: first, Name: "refund", WorkspaceID: "shop", Status: "published", DisableModelInvocation: true},
		second: {VersionID: second, Name: "refund", WorkspaceID: "shop", Status: "published"},
	})
	raw, err := s.buildSnapshot(t.Context(), "shop", "support", VersionInput{SkillVersionIDs: []string{first, second}})
	if !errors.Is(err, ErrInvalidArgument) || !strings.Contains(err.Error(), "refund") {
		t.Fatalf("two versions named refund must be rejected: snapshot=%s err=%v", raw, err)
	}
}

func TestAttachSkillVersion(t *testing.T) {
	ctx, pool := t.Context(), newAgentTestPool(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	migration, err := os.ReadFile("../../../migrations/000017_skills.up.sql")
	must(err)
	_, err = pool.Exec(ctx, string(migration))
	must(err)
	store := NewPostgresStore(pool)
	skills := skill.NewService(skill.NewPostgresStore(store.q), nil)
	svc := NewService(store, nil, nil)
	svc.ConfigureSkillResolver(skills)
	svc.ConfigureToolResolver(&snapshotResources{}) // 如果重选工具，替身会返回 order-v1。
	create := func(workspace, name, extra string, publish bool) string {
		t.Helper()
		_, v, err := skills.CreateSkill(ctx, skill.CreateSkillRequest{
			WorkspaceID: workspace, CreatedBy: "author",
			SkillMD: "---\nname: " + name + "\ndescription: example\n" + extra + "---\nbody",
		})
		must(err)
		if publish {
			must(skills.Publish(ctx, v.ID))
		}
		return v.ID
	}
	order := create("shop", "order", "", true)
	refund := create("shop", "refund", "allowed-tools: [get_order]\n", true)
	a := &domain.Agent{ID: uuid.NewString(), WorkspaceID: "shop", Name: "support"}
	limit := 42
	snap := domain.AgentSnapshot{
		ID: a.ID, SystemPrompt: "dev prompt", ModelProfileVersionID: uuid.NewString(),
		GenerationConfig: domain.GenerationConfig{MaxOutputTokens: &limit},
		ToolIDs:          []string{uuid.NewString()}, ToolVersionIDs: []string{uuid.NewString()},
		SkillVersionIDs: []string{order}, NetworkPolicySet: true, AllowNetwork: false, MaxSteps: 4,
	}
	raw, err := json.Marshal(snap)
	must(err)
	v1 := &domain.AgentVersion{ID: uuid.NewString(), SnapshotJSON: string(raw)}
	must(store.CreateAgentWithInitialVersion(ctx, a, v1))
	// v2 的内容与 dev 不同，不能直接取版本号最大的记录。
	_, err = svc.AppendVersion(ctx, "shop", a.ID, VersionInput{SystemPrompt: "different"}, "author")
	must(err)
	v3, err := svc.AttachSkillVersion(ctx, "shop", a.ID, strings.ToUpper(refund), "editor")
	must(err)
	if v3.Version != 3 || v3.AgentID != a.ID || v3.CreatedBy != "editor" || v3.ID == v1.ID {
		t.Fatalf("unexpected new version: %+v", v3)
	}
	var got domain.AgentSnapshot
	must(json.Unmarshal([]byte(v3.SnapshotJSON), &got))
	snap.SkillVersionIDs = []string{order, refund}
	if !reflect.DeepEqual(got, snap) {
		t.Fatalf("snapshot changed beyond skills: got %+v, want %+v", got, snap)
	}
	old, err := svc.GetOwnedVersion(ctx, "shop", a.ID, v1.ID)
	must(err)
	if old.SnapshotJSON != string(raw) {
		t.Fatal("old snapshot changed")
	}
	retry, err := svc.AttachSkillVersion(ctx, "shop", a.ID, refund, "another")
	must(err)
	if retry.ID != v3.ID {
		t.Fatal("retry appended another version")
	}
	for _, tc := range []struct {
		name, workspace, id string
		target              error
	}{
		{"other workspace", "elsewhere", refund, ErrAgentNotFound},
		{"other skill space", "shop", create("other", "remote", "", true), ErrInvalidArgument},
		{"draft", "shop", create("shop", "draft", "", false), ErrInvalidArgument},
		{"duplicate name", "shop", create("shop", "refund", "", true), ErrInvalidArgument},
		{"denied network", "shop", create("shop", "track", "requires_network: true\n", true), ErrInvalidArgument},
		{"missing tool", "shop", create("shop", "stock", "allowed-tools: [get_stock]\n", true), ErrInvalidArgument},
		{"missing KB", "shop", create("shop", "returns", "allowed-kbs: [kb-1]\n", true), ErrInvalidArgument},
		{"invalid id", "shop", " ", ErrInvalidArgument},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.AttachSkillVersion(ctx, tc.workspace, a.ID, tc.id, "editor"); !errors.Is(err, tc.target) {
				t.Fatalf("got %v, want %v", err, tc.target)
			}
		})
	}
	svc.ConfigureToolResolver(nil)
	if _, err := svc.AttachSkillVersion(ctx, "shop", a.ID, uuid.NewString(), "editor"); err == nil {
		t.Fatal("expected missing tool resolver error")
	}
	dev, err := svc.GetEnvBinding(ctx, "shop", a.ID, "dev")
	must(err)
	versions, err := svc.ListVersions(ctx, "shop", a.ID)
	must(err)
	if dev.VersionID != v3.ID || len(versions) != 3 {
		t.Fatalf("dev=%+v, versions=%d", dev, len(versions))
	}
}
