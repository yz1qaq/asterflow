# 给知识库服务装配 Redis 队列客户端

让知识库同步逻辑可以通过 TaskEnqueuer 投递上一步构造的 Asynq 任务。

对照固定 Final 的 jobs.Client 与 kb.TaskEnqueuer，透传 ACL 用户名和 TLS 配置以兼容现有 Redis URL。同步循环和 worker 启动留给后续。

```diff
--- /dev/null
+++ b/internal/infrastructure/jobs/jobs.go
@@ -0,0 +1,28 @@
+package jobs
+
+import (
+	"github.com/hibiken/asynq"
+	"github.com/redis/go-redis/v9"
+)
+
+// RedisOpt 让任务生产端与后续的 worker 使用相同的 Redis 配置。
+func RedisOpt(redisClient *redis.Client) asynq.RedisClientOpt {
+	opt := redisClient.Options()
+	return asynq.RedisClientOpt{
+		Network:   opt.Network,
+		Addr:      opt.Addr,
+		DB:        opt.DB,
+		Username:  opt.Username,
+		Password:  opt.Password,
+		TLSConfig: opt.TLSConfig,
+	}
+}
+
+type Client struct {
+	*asynq.Client
+}
+
+func NewClient(redisClient *redis.Client) *Client {
+	// 复用连接配置，Asynq 自己管理连接池。
+	return &Client{Client: asynq.NewClient(RedisOpt(redisClient))}
+}
--- a/internal/platform/kb/service.go
+++ b/internal/platform/kb/service.go
@@ -9,6 +9,7 @@
     "time"

     "github.com/google/uuid"
+	"github.com/hibiken/asynq"
     "github.com/yz1qaq/asterflow/internal/domain"
     "github.com/yz1qaq/asterflow/internal/runtime/retriever"
 )
@@ -34,15 +35,24 @@

 var _ Store = (*PostgresStore)(nil)

+// TaskEnqueuer 只描述同步文档时需要的投递操作。
+type TaskEnqueuer interface {
+	Enqueue(task *asynq.Task, opts ...asynq.Option) (*asynq.TaskInfo, error)
+}
+
 type Service struct {
     store     Store
     retriever retriever.Searcher
+	enqueuer TaskEnqueuer
     chunkSize int
     overlap   int
 }

-func NewService(store Store, searcher retriever.Searcher) *Service {
-	return &Service{store: store, retriever: searcher, chunkSize: 500, overlap: 100}
+func NewService(store Store, searcher retriever.Searcher, enqueuer TaskEnqueuer) *Service {
+	return &Service{
+		store: store, retriever: searcher, enqueuer: enqueuer,
+		chunkSize: 500, overlap: 100,
+	}
 }

 type CreateKBRequest struct {
--- a/cmd/server/main.go
+++ b/cmd/server/main.go
@@ -13,6 +13,7 @@
     "github.com/redis/go-redis/v9"
     "github.com/yz1qaq/asterflow/internal/api"
     "github.com/yz1qaq/asterflow/internal/config"
+	"github.com/yz1qaq/asterflow/internal/infrastructure/jobs"
     "github.com/yz1qaq/asterflow/internal/infrastructure/postgres"
     pgstore "github.com/yz1qaq/asterflow/internal/infrastructure/postgres/sqlc"
     "github.com/yz1qaq/asterflow/internal/platform/agent"
@@ -140,7 +141,9 @@

     kbStore := kb.NewPostgresStore(pgstore.New(pool))
     kbIndex := retriever.NewPgvectorRetriever(pool, retriever.NewLocalEmbedder(1536))
-	kbService := kb.NewService(kbStore, kbIndex)
+	queueClient := jobs.NewClient(redisClient)
+	defer queueClient.Close()
+	kbService := kb.NewService(kbStore, kbIndex, queueClient)

     handler := api.NewRouter(checks, iamService, modelService, promptService, api.Services{
         Agent:        agentService,
```
