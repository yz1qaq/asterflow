package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/yz1qaq/asterflow/internal/config"
	"github.com/yz1qaq/asterflow/internal/infrastructure/jobs"
	"github.com/yz1qaq/asterflow/internal/infrastructure/postgres"
	pgstore "github.com/yz1qaq/asterflow/internal/infrastructure/postgres/sqlc"
	"github.com/yz1qaq/asterflow/internal/platform/kb"
	"github.com/yz1qaq/asterflow/internal/runtime/retriever"
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("asterflow worker: %v", err)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	ctx := context.Background()
	pool, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	options, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return fmt.Errorf("invalid Redis URL")
	}
	redisClient := redis.NewClient(options)
	defer redisClient.Close()

	// 启动前确认能连到配置的队列。
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	err = redisClient.Ping(pingCtx).Err()
	cancel()
	if err != nil {
		return fmt.Errorf("ping Redis: %w", err)
	}

	// worker 在自己的进程里创建 Service，使用与 API 相同的数据库和嵌入器。
	store := kb.NewPostgresStore(pgstore.New(pool))
	embedder, err := retriever.NewEmbedder(cfg.EmbedderKind, cfg.EmbedderDim, cfg.EmbedderBaseURL, cfg.EmbedderAPIKey, cfg.EmbedderModel)
	if err != nil {
		return fmt.Errorf("configure knowledge base embedder: %w", err)
	}
	index := retriever.NewPgvectorRetriever(pool, retriever.NewEmbeddingCache(embedder))
	service := kb.NewService(store, index, nil)

	// 注册任务类型与回调的对应关系，再进入消费循环。
	server := jobs.NewServer(redisClient, 10)
	server.HandleFunc(kb.TypeIngestDocument, service.HandleIngest())
	return server.Start()
}
