package main

import (
	"bytes"
	"log"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/yz1qaq/asterflow/internal/domain"
	pgstore "github.com/yz1qaq/asterflow/internal/infrastructure/postgres/sqlc"
	"github.com/yz1qaq/asterflow/internal/platform/audit"
)

func TestSkillTablesMigration(t *testing.T) {
	db := newMigrationDB(t)
	t.Setenv("ASTERFLOW_DATABASE_URL", db.url)
	dir := migrationFiles(t, filepath.Join("..", ".."), "000017_skills")
	migrate := func(args ...string) {
		t.Helper()
		if err := run(append([]string{"-path", dir}, args...)); err != nil {
			t.Fatal(err)
		}
	}
	migrate("-up")

	skill, v1, v2 := uuid.New(), uuid.New(), uuid.New()
	db.exec(t, "INSERT INTO skills (id, workspace_id, name) VALUES ($1, 'shop', 'order_exception_triage')", skill)
	const insert = "INSERT INTO skill_versions (id, skill_id, version) VALUES ($1, $2, $3)"
	db.exec(t, insert, v1, skill, 1)
	db.exec(t, insert, v2, skill, 2)
	db.wantCode(t, "23505", insert, uuid.New(), skill, 1)
	db.exec(t, "INSERT INTO skill_subscriptions (skill_id, version_id, agent_id) VALUES ($1, $2, 'support')", skill, v1)
	var got int
	if err := db.conn.QueryRow(db.ctx, "SELECT count(*) FROM skill_subscriptions WHERE version_id = $1", v1).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != 1 {
		t.Fatalf("expected one subscription to v1, got %d", got)
	}
	migrate("-down", "1")
	if got := db.count(t, "SELECT count(*) FROM pg_tables WHERE schemaname = current_schema() AND tablename IN ('skills','skill_versions','skill_subscriptions')"); got != 0 {
		t.Fatalf("rollback left %d skill tables", got)
	}
	migrate("-up")
}

func TestSkillSubscriptionUnique(t *testing.T) {
	db := newMigrationDB(t)
	t.Setenv("ASTERFLOW_DATABASE_URL", db.url)
	dir := migrationFiles(t, filepath.Join("..", ".."), "000017_skills", "000018_skill_subscription_unique")
	migrate := func(args ...string) {
		t.Helper()
		if err := run(append([]string{"-path", dir}, args...)); err != nil {
			t.Fatal(err)
		}
	}
	migrate("-up")
	skill, v1, v2 := uuid.New(), uuid.New(), uuid.New()
	db.exec(t, "INSERT INTO skills (id, workspace_id, name) VALUES ($1, 'shop', 'order')", skill)
	db.exec(t, "INSERT INTO skill_versions (id, skill_id, version, status) VALUES ($1, $2, 1, 'published'), ($3, $2, 2, 'published')", v1, skill, v2)
	args := pgstore.CreateSkillSubscriptionParams{
		SkillID: skill, VersionID: v2, AgentID: "support", WorkspaceID: "shop",
	}

	// 两个独立连接同时提交相同订阅，两次调用都应成功。
	other, err := pgx.Connect(db.ctx, db.url)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close(db.ctx)
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, conn := range []*pgx.Conn{db.conn, other} {
		go func(q *pgstore.Queries) {
			<-start
			results <- q.CreateSkillSubscription(db.ctx, args)
		}(pgstore.New(conn))
	}
	close(start)
	for range 2 {
		if err := <-results; err != nil {
			t.Errorf("subscribe: %v", err)
		}
	}
	if got := db.count(t, "SELECT count(*) FROM skill_subscriptions"); got != 1 {
		t.Fatalf("concurrent inserts left %d subscriptions", got)
	}

	// 不同版本和不同 Agent 的订阅均应保留。
	q := pgstore.New(db.conn)
	args.VersionID = v1
	if err := q.CreateSkillSubscription(db.ctx, args); err != nil {
		t.Fatal(err)
	}
	args.AgentID = "returns"
	if err := q.CreateSkillSubscription(db.ctx, args); err != nil {
		t.Fatal(err)
	}
	if got := db.count(t, "SELECT count(*) FROM skill_subscriptions"); got != 3 {
		t.Fatalf("distinct subscriptions: got %d, want 3", got)
	}

	// 绕过 ON CONFLICT 验证数据库约束，回退后保留旧数据。
	const insert = "INSERT INTO skill_subscriptions (skill_id, version_id, agent_id, workspace_id) VALUES ($1, $2, 'support', 'shop')"
	db.wantCode(t, "23505", insert, skill, v2)
	migrate("-down", "1")
	db.exec(t, insert, skill, v2)
	if got := db.count(t, "SELECT count(*) FROM skill_subscriptions"); got != 4 {
		t.Fatalf("rollback and duplicate insert left %d subscriptions", got)
	}
}

func TestSkillTriggerMigration(t *testing.T) {
	db := newMigrationDB(t)
	t.Setenv("ASTERFLOW_DATABASE_URL", db.url)
	dir := migrationFiles(t, filepath.Join("..", ".."),
		"000009_agents", "000010_conversations", "000019_skill_triggers")
	migrate := func(args ...string) {
		t.Helper()
		if err := run(append([]string{"-path", dir}, args...)); err != nil {
			t.Fatal(err)
		}
	}
	migrate("-up")
	agent, version, conv := uuid.New(), uuid.New(), uuid.New()
	db.exec(t, "INSERT INTO agents (id, workspace_id, name) VALUES ($1, 'shop', 'support')", agent)
	db.exec(t, "INSERT INTO agent_versions (id, agent_id, version) VALUES ($1, $2, 1)", version, agent)
	db.exec(t, `INSERT INTO conversations (id, workspace_id, agent_id, agent_version_id, user_id)
		VALUES ($1, 'shop', $2, $3, 'member')`, conv, agent, version)

	// 同一会话可以先由用户点名，之后再由模型自主触发同一版本。
	store := audit.NewPostgresStore(pgstore.New(db.conn))
	service := audit.NewService(store)
	skillVersion := uuid.New()
	trigger := domain.SkillTriggerInput{
		WorkspaceID: "shop", ConversationID: conv.String(),
		SkillVersionID: skillVersion.String(), SkillName: "refund", Source: "other",
	}

	// 让 PostgreSQL 拒绝非法来源，确认审计记录失败后仍能继续写下一条。
	var logs bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&logs)
	service.RecordSkillTrigger(db.ctx, trigger)
	if !strings.Contains(logs.String(), conv.String()) || !strings.Contains(logs.String(), "refund") ||
		!strings.Contains(logs.String(), "23514") {
		t.Fatalf("missing trigger error context: %s", logs.String())
	}
	if db.count(t, "SELECT count(*) FROM skill_triggers") != 0 {
		t.Fatal("failed trigger unexpectedly persisted")
	}
	logs.Reset()
	for _, source := range []string{"user", "model"} {
		trigger.Source = source
		service.RecordSkillTrigger(db.ctx, trigger)
		var n int
		err := db.conn.QueryRow(db.ctx, `SELECT count(*) FROM skill_triggers
			WHERE workspace_id = 'shop' AND conversation_id = $1 AND skill_version_id = $2
			AND skill_name = 'refund' AND source = $3 AND success AND triggered_at IS NOT NULL`,
			conv, skillVersion, source).Scan(&n)
		if err != nil || n != 1 {
			t.Fatalf("trigger %s: count=%d err=%v", source, n, err)
		}
	}

	if logs.Len() != 0 {
		t.Fatalf("unexpected successful trigger log: %s", logs.String())
	}

	// 即使绕过 Go 直接写入，数据库也应拒绝缺失的技能版本。
	const insert = "INSERT INTO skill_triggers (id, workspace_id, conversation_id, skill_version_id, source) VALUES ($1, 'shop', $2, $3, $4)"
	db.wantCode(t, "23502", insert, uuid.New(), conv, nil, "user")
	db.wantCode(t, "23514", insert, uuid.New(), conv, skillVersion, "other")
	db.wantCode(t, "23503", insert, uuid.New(), uuid.New(), skillVersion, "user")

	// 无效输入不能写入新记录；数据库错误也要返回给上层。
	for _, bad := range []struct{ conv, version, source string }{
		{"bad", skillVersion.String(), "user"},
		{conv.String(), "", "user"},
		{conv.String(), "bad", "model"},
		{conv.String(), skillVersion.String(), "other"},
	} {
		invalid := trigger
		invalid.ConversationID, invalid.SkillVersionID, invalid.Source = bad.conv, bad.version, bad.source
		if err := store.InsertSkillTrigger(db.ctx, invalid); err == nil {
			t.Fatalf("invalid trigger accepted: %+v", bad)
		}
	}
	db.exec(t, "INSERT INTO skill_triggers (id, workspace_id, conversation_id, skill_version_id) VALUES ($1, 'shop', $2, $3)", uuid.New(), conv, skillVersion)
	if db.count(t, "SELECT count(*) FROM skill_triggers WHERE skill_name = '' AND source = 'model' AND success") != 1 {
		t.Fatal("missing default trigger source or status")
	}
	if db.count(t, "SELECT count(*) FROM skill_triggers") != 3 {
		t.Fatal("expected exactly three successful trigger inserts")
	}
	db.exec(t, "DELETE FROM conversations WHERE id = $1", conv)
	if db.count(t, "SELECT count(*) FROM skill_triggers") != 0 {
		t.Fatal("deleting a conversation must remove its triggers")
	}
	migrate("-down", "1")
	if db.count(t, "SELECT count(*) FROM pg_tables WHERE schemaname = current_schema() AND tablename = 'skill_triggers'") != 0 {
		t.Fatal("rollback left skill_triggers")
	}
	migrate("-up")
	if db.count(t, "SELECT count(*) FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'skill_triggers_workspace_created'") != 1 {
		t.Fatal("reapplying must recreate the workspace index")
	}
}
