package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/yz1qaq/asterflow/internal/api"
	"github.com/yz1qaq/asterflow/internal/config"
	"github.com/yz1qaq/asterflow/internal/infrastructure/jobs"
	"github.com/yz1qaq/asterflow/internal/infrastructure/postgres"
	pgstore "github.com/yz1qaq/asterflow/internal/infrastructure/postgres/sqlc"
	"github.com/yz1qaq/asterflow/internal/platform/agent"
	"github.com/yz1qaq/asterflow/internal/platform/audit"
	"github.com/yz1qaq/asterflow/internal/platform/conversation"
	"github.com/yz1qaq/asterflow/internal/platform/iam"
	"github.com/yz1qaq/asterflow/internal/platform/kb"
	"github.com/yz1qaq/asterflow/internal/platform/modelconfig"
	"github.com/yz1qaq/asterflow/internal/platform/prompt"
	"github.com/yz1qaq/asterflow/internal/platform/skill"
	"github.com/yz1qaq/asterflow/internal/platform/tool"
	"github.com/yz1qaq/asterflow/internal/runtime/engine"
	"github.com/yz1qaq/asterflow/internal/runtime/llm"
	"github.com/yz1qaq/asterflow/internal/runtime/promptcache"
	"github.com/yz1qaq/asterflow/internal/runtime/retriever"
	"github.com/yz1qaq/asterflow/internal/runtime/sandbox"
	"github.com/yz1qaq/asterflow/internal/runtime/tooling"
)

//程序的总入口,初始化组件、连接数据库、启动http服务

func main() {
	if err := start(); err != nil {
		log.Printf("asterflow server: %v", err)
		os.Exit(1)
	}
}

func start() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	ctx, stop := signal.NotifyContext(
		context.Background(), os.Interrupt, syscall.SIGTERM,
	)
	defer stop()

	//连接数据库
	pool, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("open PostgreSQL: %w", err)
	}
	defer pool.Close()
	store := iam.NewPostgresStore(pool)

	iamService := iam.NewService(store, []byte(cfg.JWTSecretKey))

	credentialCipher, err := modelconfig.NewCipher(
		[]byte(cfg.CredentialSecretKey),
	)
	if err != nil {
		return fmt.Errorf("initialize credential cipher: %w", err)
	}

	modelStore := modelconfig.NewPostgresStore(pool)
	modelService := modelconfig.NewService(modelStore, credentialCipher)

	redisOptions, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return fmt.Errorf("parse Redis URL: %w", err)
	}
	redisClient := redis.NewClient(redisOptions)
	defer redisClient.Close()
	pingCtx, cancelPing := context.WithTimeout(ctx, 5*time.Second)
	err = redisClient.Ping(pingCtx).Err()
	cancelPing()
	if err != nil {
		return fmt.Errorf("connect Redis: %w", err)
	}

	promptStore := prompt.NewPostgresStore(pool)
	promptCache := promptcache.NewCache()
	promptService := prompt.NewServiceWithCache(
		promptStore,
		modelService,
		promptCache,
		promptcache.NewRedisPublisher(redisClient),
	)
	go func() {
		if err := promptcache.NewSubscriber(redisClient, promptCache).Run(ctx); err != nil && ctx.Err() == nil {
			log.Printf("prompt cache subscriber stopped: %v", err)
		}
	}()

	agentStore := agent.NewPostgresStore(pool)
	agentService := agent.NewService(agentStore, promptService, modelService)

	gateway := llm.NewFailoverGateway(modelService, llm.NewEinoOpenAIClient())

	auditStore := audit.NewPostgresStore(pgstore.New(pool))
	auditService := audit.NewService(auditStore)
	executor := engine.NewExecutor(promptService, gateway).WithAudit(auditService)

	conversationStore := conversation.NewPostgresStore(pool)
	conversationService := conversation.NewService(conversationStore, agentService, promptService, executor)

	toolStore := tool.NewPostgresStore(pool)
	toolService := tool.NewService(toolStore)

	// 只为显式指定的主机提供私网例外。
	endpointPolicy := tool.NewEndpointPolicy(strings.Split(cfg.ToolAllowedHosts, ","), false)
	toolService.ConfigureSecurity(credentialCipher, endpointPolicy)
	toolRegistry, err := tooling.NewRegistry(endpointPolicy)
	if err != nil {
		return fmt.Errorf("initialize tool registry: %w", err)
	}
	toolRegistry.ConfigureVersionLoader(toolService)
	// 试跑 API 和 Agent 共用这个 Registry，也共用同一个 Runner 客户端。
	runner, err := sandbox.NewClientWithTimeout(
		cfg.SandboxRunnerURL,
		cfg.SandboxRunnerToken,
		cfg.SandboxRunnerTimeout,
	)
	if err != nil {
		return fmt.Errorf("initialize sandbox runner client: %w", err)
	}
	toolRegistry.ConfigureSandbox(runner)

	executor.ConfigureTools(toolRegistry)
	checks := api.ReadinessChecks{
		pool.Ping,
		func(ctx context.Context) error {
			return redisClient.Ping(ctx).Err()
		},
		runner.Check,
	}

	kbStore := kb.NewPostgresStore(pgstore.New(pool))
	embedder, err := retriever.NewEmbedder(cfg.EmbedderKind, cfg.EmbedderDim, cfg.EmbedderBaseURL, cfg.EmbedderAPIKey, cfg.EmbedderModel)
	if err != nil {
		return fmt.Errorf("configure knowledge base embedder: %w", err)
	}
	kbIndex := retriever.NewPgvectorRetriever(pool, retriever.NewEmbeddingCache(embedder))
	queueClient := jobs.NewClient(redisClient)
	defer queueClient.Close()
	kbService := kb.NewService(kbStore, kbIndex, queueClient)
	kbService.ConfigureMarkdownAllowedRoots(cfg.KBMarkdownAllowedRoots)

	toolRegistry.RegisterSDK(tooling.KBSearchSDKName, newKBSearchExecutor(kbService))
	skillStore := skill.NewPostgresStore(pgstore.New(pool))
	skillService := skill.NewService(skillStore, toolService).WithKBChecker(kbService)

	agentService.ConfigureKBResolver(kbService)
	agentService.ConfigureSkillResolver(skillService)
	agentService.ConfigureToolResolver(toolService)

	handler := api.NewRouter(checks, iamService, modelService, promptService, api.Services{
		Agent:        agentService,
		Conversation: conversationService,
		Tool:         toolService,
		ToolRegistry: toolRegistry,
		KB:           kbService,
		Skill:        skillService,
	})

	if cfg.AutoseedAdmin {
		seedCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := iamService.EnsureSeedAdmin(
			seedCtx,
			cfg.AutoseedAdminEmail,
			cfg.AutoseedAdminPassword,
		)
		cancel()

		if err != nil {
			return fmt.Errorf("initialize admin: %w", err)
		}
	}

	log.Printf("starting HTTP server on %s", cfg.HTTPAddr)

	return run(ctx, handler, cfg.HTTPAddr)
}

// newKBSearchExecutor 把已有的混合检索包装成内置工具的执行函数。
func newKBSearchExecutor(service *kb.Service) tooling.ExecutorFunc {
	return func(ctx context.Context, args json.RawMessage) (string, error) {
		var in struct {
			KBID  string `json:"kb_id"`
			Query string `json:"query"`
			TopK  int    `json:"top_k"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return "", fmt.Errorf("decode KB search arguments: %w", err)
		}

		// SearchMode 统一处理 top_k 的默认值，Agent 工具固定使用混合检索。
		passages, err := service.SearchMode(ctx, in.KBID, in.Query, in.TopK, retriever.ModeHybrid)
		if err != nil {
			return "", err
		}

		// Executor 返回字符串，把片段连同文档 ID、分块 ID 和得分交回调用方。
		out, err := json.Marshal(passages)
		if err != nil {
			return "", err
		}
		return string(out), nil
	}
}
