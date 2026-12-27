package skill

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/yz1qaq/asterflow/internal/domain"
	pgstore "github.com/yz1qaq/asterflow/internal/infrastructure/postgres/sqlc"
)

type versionLookupStore struct {
	Store
}

func (versionLookupStore) GetSkill(_ context.Context, id string) (*domain.Skill, error) {
	return &domain.Skill{ID: id, WorkspaceID: "shop"}, nil
}

func (versionLookupStore) GetSkillVersion(_ context.Context, id string) (*domain.SkillVersion, error) {
	switch id {
	case "order-v1":
		return &domain.SkillVersion{ID: id, SkillID: "order", Status: "published"}, nil
	case "order-v2":
		return &domain.SkillVersion{ID: id, SkillID: "order", Status: "draft"}, nil
	case "refund-v1":
		return &domain.SkillVersion{ID: id, SkillID: "refund", Status: "published"}, nil
	default:
		return nil, ErrSkillNotFound
	}
}

func TestValidateVersion(t *testing.T) {
	svc := &Service{store: versionLookupStore{}}
	for _, tc := range []struct {
		name             string
		workspace        string
		version          string
		requirePublished bool
		want             error
	}{
		{"draft_for_publish", "shop", "order-v2", false, nil},
		{"draft_for_subscription", "shop", "order-v2", true, ErrInvalidSkill},
		{"published_for_subscription", "shop", "order-v1", true, nil},
		{"other_skill_for_publish", "shop", "refund-v1", false, ErrSkillNotFound},
		{"other_skill_for_subscription", "shop", "refund-v1", true, ErrSkillNotFound},
		{"other_workspace", "other", "order-v1", false, ErrSkillNotFound},
		{"missing_version", "shop", "missing", false, ErrSkillNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := svc.ValidateVersion(t.Context(), "order", tc.version, tc.workspace, tc.requirePublished)
			if !errors.Is(err, tc.want) {
				t.Fatalf("ValidateVersion(order, %s) = %v, want %v", tc.version, err, tc.want)
			}
		})
	}
}

// 用空查询结果走过 sqlc 和真实 Store 的错误处理。
type emptyVersionDB struct {
	pgstore.DBTX
}

func (db emptyVersionDB) QueryRow(context.Context, string, ...any) pgx.Row {
	return db
}

func (emptyVersionDB) Scan(...any) error {
	return pgx.ErrNoRows
}

func TestGetSkillVersionErrors(t *testing.T) {
	store := NewPostgresStore(pgstore.New(emptyVersionDB{}))
	for _, tc := range []struct {
		name string
		id   string
		want error
	}{
		{"malformed_uuid", "v2", ErrInvalidSkill},
		{"missing_row", "00000000-0000-0000-0000-000000000002", ErrSkillNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := store.GetSkillVersion(t.Context(), tc.id)
			if !errors.Is(err, tc.want) {
				t.Fatalf("GetSkillVersion(%q) = %v, want %v", tc.id, err, tc.want)
			}
		})
	}
}

type specLookupStore struct {
	versionLookupStore
	versions map[string]*domain.SkillVersion
}

func (s specLookupStore) GetSkillVersion(_ context.Context, id string) (*domain.SkillVersion, error) {
	if v := s.versions[id]; v != nil {
		return v, nil
	}
	return nil, ErrSkillNotFound
}

func (specLookupStore) ListSubscriptionsForAgent(_ context.Context, id string) ([]*domain.SkillSubscription, error) {
	if id != "support" {
		return nil, nil
	}
	return []*domain.SkillSubscription{{VersionID: "order-v2"}, {VersionID: "order-v1"}}, nil
}

func TestGetSpec(t *testing.T) {
	store := specLookupStore{versions: map[string]*domain.SkillVersion{
		"order-v2": {
			ID: "order-v2", SkillID: "order", BodyMD: "check shipment", Status: "draft",
			FrontmatterJSON: `{"name":"triage","description":"orders","allowed_tools":["get_order"],"allowed_kbs":["shipping"],"disable_model_invocation":true,"requires_network":true}`,
		},
	}}
	svc := NewService(store, nil)
	got, err := svc.GetSpec(t.Context(), "order-v2")
	want := &Spec{
		VersionID: "order-v2", WorkspaceID: "shop", Name: "triage", Description: "orders",
		Body: "check shipment", AllowedTools: []string{"get_order"}, AllowedKBs: []string{"shipping"},
		DisableModelInvocation: true, RequiresNetwork: true, Status: "draft",
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("GetSpec = %+v, %v, want %+v", got, err, want)
	}
	if _, err := svc.GetSpec(t.Context(), "missing"); !errors.Is(err, ErrSkillNotFound) {
		t.Fatalf("missing version: %v", err)
	}
}

func TestSpecsForAgent(t *testing.T) {
	store := specLookupStore{versions: map[string]*domain.SkillVersion{
		"order-v1": {ID: "order-v1", SkillID: "order", BodyMD: "old", FrontmatterJSON: "{}", Status: "published"},
		"order-v2": {ID: "order-v2", SkillID: "order", BodyMD: "new", FrontmatterJSON: "{}", Status: "published"},
	}}
	svc := NewService(store, nil)
	got, err := svc.SpecsForAgent(t.Context(), "support")
	if err != nil || len(got) != 2 || got[0].Body != "new" || got[1].Body != "old" {
		t.Fatalf("want subscribed versions in order, got %+v, %v", got, err)
	}
	if got, err := svc.SpecsForAgent(t.Context(), "other"); err != nil || len(got) != 0 {
		t.Fatalf("unsubscribed agent: %+v, %v", got, err)
	}

	// 第二条声明损坏时，不能把第一条当作完整结果返回。
	store.versions["order-v1"].FrontmatterJSON = "{"
	got, err = svc.SpecsForAgent(t.Context(), "support")
	if got != nil || err == nil || !strings.Contains(err.Error(), "order-v1") {
		t.Fatalf("broken version: %+v, %v", got, err)
	}
}

type publishStore struct {
	specLookupStore
}

func (s publishStore) UpdateSkillVersionStatus(_ context.Context, id, status string) error {
	version := s.versions[id]
	if version == nil {
		return ErrSkillNotFound
	}
	version.Status = status
	return nil
}

type publishCatalogue struct{}

func (publishCatalogue) ToolExistsByName(_ context.Context, workspaceID, name string) (bool, error) {
	return (workspaceID == "shop" && name == "get_order") ||
		(workspaceID == "other" && name == "get_other_order"), nil
}

func (publishCatalogue) KBExists(_ context.Context, workspaceID, id string) (bool, error) {
	return (workspaceID == "shop" && id == "kb-refund") ||
		(workspaceID == "other" && id == "kb-private"), nil
}

func TestPublishChecksDraftReferencesInSkillWorkspace(t *testing.T) {
	for _, tc := range []struct {
		name, toolName, kbID, wantStatus string
		wantInvalid                      bool
	}{
		{"same workspace", "get_order", "kb-refund", "published", false},
		{"tool belongs to another workspace", "get_other_order", "kb-refund", "draft", true},
		{"knowledge base belongs to another workspace", "get_order", "kb-private", "draft", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draft := &domain.SkillVersion{
				ID: "refund-v2", SkillID: "refund", Status: "draft", BodyMD: "Check refund policy",
				FrontmatterJSON: fmt.Sprintf(`{"name":"refund","description":"refund policy","allowed_tools":[%q],"allowed_kbs":[%q]}`, tc.toolName, tc.kbID),
			}
			previous := &domain.SkillVersion{ID: "refund-v1", SkillID: "refund", Status: "published"}
			store := publishStore{specLookupStore{versions: map[string]*domain.SkillVersion{
				draft.ID: draft, previous.ID: previous,
			}}}
			catalogue := publishCatalogue{}
			err := NewService(store, catalogue).WithKBChecker(catalogue).Publish(t.Context(), draft.ID)
			if (tc.wantInvalid && !errors.Is(err, ErrInvalidSkill)) || (!tc.wantInvalid && err != nil) {
				t.Fatalf("Publish(%s): %v, want invalid=%t", draft.ID, err, tc.wantInvalid)
			}
			if draft.Status != tc.wantStatus || previous.Status != "published" {
				t.Fatalf("draft=%q, previous=%q", draft.Status, previous.Status)
			}
		})
	}
}
