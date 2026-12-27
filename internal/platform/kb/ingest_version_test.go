package kb

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"
	pgstore "github.com/yz1qaq/asterflow/internal/infrastructure/postgres/sqlc"
	"github.com/yz1qaq/asterflow/internal/runtime/retriever"
)

// 使用独立队列记录成功入队的任务，以便控制 worker 的完成顺序。
type versionTestQueue struct {
	client *asynq.Client
	name   string
	tasks  []*asynq.Task
}

func (q *versionTestQueue) Enqueue(task *asynq.Task, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	info, err := q.client.Enqueue(task, append(opts, asynq.Queue(q.name))...)
	if err == nil {
		q.tasks = append(q.tasks, task)
	}
	return info, err
}

func TestIngestOlderTaskCannotOverwriteCurrentDocument(t *testing.T) {
	dsn, redisURL := os.Getenv("ASTERFLOW_KB_TEST_DATABASE_URL"), os.Getenv("ASTERFLOW_TEST_REDIS_URL")
	if dsn == "" || redisURL == "" {
		t.Skip("requires a dedicated pgvector test database and Redis")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	name := "kb_version_" + uuid.New().String()[:8]
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+name); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := pool.Exec(ctx, "DROP SCHEMA "+name+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	if _, err := pool.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA public"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "SET search_path TO "+name+", public"); err != nil {
		t.Fatal(err)
	}
	for _, migration := range []string{"000014_kb_sources", "000015_kb_documents_jobs", "000016_kb_chunks"} {
		sql, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", migration+".up.sql"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(sql)); err != nil {
			t.Fatal(err)
		}
	}
	opt, err := asynq.ParseRedisURI(redisURL)
	if err != nil {
		t.Fatal(err)
	}
	client := asynq.NewClient(opt)
	defer client.Close()
	inspector := asynq.NewInspector(opt)
	defer inspector.Close()
	queue := &versionTestQueue{client: client, name: name}
	defer func() {
		if len(queue.tasks) > 0 {
			if err := inspector.DeleteQueue(name, true); err != nil {
				t.Error(err)
			}
		}
	}()
	store := NewPostgresStore(pgstore.New(pool))
	svc := NewService(store, retriever.NewPgvectorRetriever(pool, retriever.NewLocalEmbedder(1536)), queue)
	base, err := svc.CreateKB(ctx, CreateKBRequest{CreatedBy: "tester", WorkspaceID: "space", Name: "returns"})
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	path := filepath.Join(root, "returns.md")
	for _, body := range []string{"old policy", "new policy"} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		res, err := svc.SyncMarkdownFolder(ctx, base.ID, root)
		if err != nil {
			t.Fatal(err)
		}
		if res.Ingested != 1 {
			t.Fatalf("expected one task for %q, got %+v", body, res)
		}
	}
	// 新版先处理，旧版后返回，随后同一旧任务再重试一次。
	for _, i := range []int{1, 0, 0} {
		if err := svc.HandleIngest()(ctx, queue.tasks[i]); err != nil {
			t.Fatal(err)
		}
	}
	var text, status string
	if err := pool.QueryRow(ctx, "SELECT c.content,d.status FROM kb_chunks c JOIN kb_documents d ON c.doc_id=d.id").Scan(&text, &status); err != nil {
		t.Fatal(err)
	}
	if text != "new policy" || status != "processed" {
		t.Fatalf("got text=%q status=%q", text, status)
	}
	id := docID(base.ID, path)
	if err := store.MarkDocumentIngestFailed(ctx, id, "stale hash"); err != nil {
		t.Fatal(err)
	}
	res, err := svc.SyncMarkdownFolder(ctx, base.ID, root)
	if err != nil || res.Skipped != 1 {
		t.Fatalf("unchanged sync: %+v, %v", res, err)
	}
	var obsolete int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM kb_ingest_jobs WHERE stage='superseded' AND finished_at IS NOT NULL").Scan(&obsolete); err != nil {
		t.Fatal(err)
	}
	if obsolete != 2 {
		t.Fatalf("expected two superseded jobs, got %d", obsolete)
	}
}
