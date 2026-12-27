package jobs

import (
	"context"
	"log"

	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

// RedisOpt 让任务生产端与后续的 worker 使用相同的 Redis 配置。
func RedisOpt(redisClient *redis.Client) asynq.RedisClientOpt {
	opt := redisClient.Options()
	return asynq.RedisClientOpt{
		Network:   opt.Network,
		Addr:      opt.Addr,
		DB:        opt.DB,
		Username:  opt.Username,
		Password:  opt.Password,
		TLSConfig: opt.TLSConfig,
	}
}

type Client struct {
	*asynq.Client
}

func NewClient(redisClient *redis.Client) *Client {
	// 复用连接配置，Asynq 自己管理连接池。
	return &Client{Client: asynq.NewClient(RedisOpt(redisClient))}
}

type Server struct {
	*asynq.Server
	mux *asynq.ServeMux
}

func NewServer(redisClient *redis.Client, concurrency int) *Server {
	// 权重控制从不同队列取任务的比例，并发上限控制同时处理多少个任务。
	cfg := asynq.Config{
		Concurrency: concurrency,
		Queues:      map[string]int{"critical": 6, "default": 3, "low": 1},
		ErrorHandler: asynq.ErrorHandlerFunc(func(_ context.Context, task *asynq.Task, err error) {
			log.Printf("job failed: type=%s error=%v", task.Type(), err)
		}),
	}
	return &Server{
		Server: asynq.NewServer(RedisOpt(redisClient), cfg),
		mux:    asynq.NewServeMux(),
	}
}

func (s *Server) HandleFunc(taskType string, handler asynq.HandlerFunc) {
	s.mux.HandleFunc(taskType, handler)
}

func (s *Server) Start() error {
	// Run 持续消费任务，并负责在收到退出信号时关闭 worker。
	return s.Server.Run(s.mux)
}
