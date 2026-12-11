# 用独立 worker 消费知识库摄取任务

在 internal/infrastructure/jobs/jobs.go 增加 Server、注册与启动方法；新建 cmd/worker/main.go；在 Makefile 添加独立 worker 目标。

对照固定 Final 的 jobs.Server、ServeMux、并发 10、队列权重与回调注册。此处仅装配知识库任务，并沿用当前 API 的本地 1536 维嵌入配置。

```diff
--- a/internal/infrastructure/jobs/jobs.go
+++ b/internal/infrastructure/jobs/jobs.go
@@ -1,6 +1,9 @@
 package jobs

 import (
+	"context"
+	"log"
+
     "github.com/hibiken/asynq"
     "github.com/redis/go-redis/v9"
 )
@@ -26,3 +29,32 @@
     // 复用连接配置，Asynq 自己管理连接池。
     return &Client{Client: asynq.NewClient(RedisOpt(redisClient))}
 }
+
+type Server struct {
+	*asynq.Server
+	mux *asynq.ServeMux
+}
+
+func NewServer(redisClient *redis.Client, concurrency int) *Server {
+	// 权重控制从不同队列取任务的比例，并发上限控制同时处理多少个任务。
+	cfg := asynq.Config{
+		Concurrency: concurrency,
+		Queues:      map[string]int{"critical": 6, "default": 3, "low": 1},
+		ErrorHandler: asynq.ErrorHandlerFunc(func(_ context.Context, task *asynq.Task, err error) {
+			log.Printf("job failed: type=%s error=%v", task.Type(), err)
+		}),
+	}
+	return &Server{
+		Server: asynq.NewServer(RedisOpt(redisClient), cfg),
+		mux:    asynq.NewServeMux(),
+	}
+}
+
+func (s *Server) HandleFunc(taskType string, handler asynq.HandlerFunc) {
+	s.mux.HandleFunc(taskType, handler)
+}
+
+func (s *Server) Start() error {
+	// Run 持续消费任务，并负责在收到退出信号时关闭 worker。
+	return s.Server.Run(s.mux)
+}
--- /dev/null
+++ b/cmd/worker/main.go
@@ -0,0 +1,60 @@
+package main
+
+import (
+	"context"
+	"fmt"
+	"log"
+	"time"
+
+	"github.com/redis/go-redis/v9"
+	"github.com/yz1qaq/asterflow/internal/config"
+	"github.com/yz1qaq/asterflow/internal/infrastructure/jobs"
+	"github.com/yz1qaq/asterflow/internal/infrastructure/postgres"
+	pgstore "github.com/yz1qaq/asterflow/internal/infrastructure/postgres/sqlc"
+	"github.com/yz1qaq/asterflow/internal/platform/kb"
+	"github.com/yz1qaq/asterflow/internal/runtime/retriever"
+)
+
+func main() {
+	if err := run(); err != nil {
+		log.Fatalf("asterflow worker: %v", err)
+	}
+}
+
+func run() error {
+	cfg, err := config.Load()
+	if err != nil {
+		return fmt.Errorf("load config: %w", err)
+	}
+	ctx := context.Background()
+	pool, err := postgres.Open(ctx, cfg.DatabaseURL)
+	if err != nil {
+		return err
+	}
+	defer pool.Close()
+
+	options, err := redis.ParseURL(cfg.RedisURL)
+	if err != nil {
+		return fmt.Errorf("invalid Redis URL")
+	}
+	redisClient := redis.NewClient(options)
+	defer redisClient.Close()
+
+	// 启动前确认能连到配置的队列。
+	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
+	err = redisClient.Ping(pingCtx).Err()
+	cancel()
+	if err != nil {
+		return fmt.Errorf("ping Redis: %w", err)
+	}
+
+	// worker 在自己的进程里创建 Service，使用与 API 相同的数据库和嵌入器。
+	store := kb.NewPostgresStore(pgstore.New(pool))
+	index := retriever.NewPgvectorRetriever(pool, retriever.NewLocalEmbedder(1536))
+	service := kb.NewService(store, index, nil)
+
+	// 注册任务类型与回调的对应关系，再进入消费循环。
+	server := jobs.NewServer(redisClient, 10)
+	server.HandleFunc(kb.TypeIngestDocument, service.HandleIngest())
+	return server.Start()
+}
--- a/Makefile
+++ b/Makefile
@@ -109,3 +109,9 @@
     npm --prefix web/admin run build

 web-check: web-test web-build
+
+.PHONY: worker
+worker: require-env
+	mkdir -p bin
+	$(ASTERFLOW_GO) build -mod=readonly -o bin/asterflow-worker ./cmd/worker
+	@$(ENV_SOURCE); exec ./bin/asterflow-worker
```
