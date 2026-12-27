package config

import (
	"fmt"
	"math"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type Config struct {
	HTTPAddr              string
	DatabaseURL           string
	RedisURL              string
	JWTSecretKey          string
	AutoseedAdmin         bool
	AutoseedAdminEmail    string
	AutoseedAdminPassword string
	CredentialSecretKey   string
	ToolAllowedHosts      string

	SandboxRunnerURL     string
	SandboxRunnerToken   string
	SandboxRunnerTimeout time.Duration

	KBMarkdownAllowedRoots                                       []string
	EmbedderKind, EmbedderModel, EmbedderBaseURL, EmbedderAPIKey string
	EmbedderDim                                                  int
}

func Load() (Config, error) {
	addr, exists := os.LookupEnv("ASTERFLOW_HTTP_ADDR")
	if !exists {
		addr = ":18090"
	}

	if addr == "" || strings.IndexFunc(addr, unicode.IsSpace) >= 0 {
		return Config{}, fmt.Errorf(
			"ASTERFLOW_HTTP_ADDR must not be empty or contain whitespace",
		)
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return Config{}, fmt.Errorf(
			"invalid ASTERFLOW_HTTP_ADDR: %w", err,
		)
	}
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil || number == 0 {
		return Config{}, fmt.Errorf(
			"ASTERFLOW_HTTP_ADDR port must be between 1 and 65535",
		)
	}

	databaseURL := os.Getenv("ASTERFLOW_DATABASE_URL")
	if strings.TrimSpace(databaseURL) == "" {
		return Config{}, fmt.Errorf(
			"ASTERFLOW_DATABASE_URL is required",
		)
	}

	jwtSecretKey := os.Getenv("ASTERFLOW_JWT_SECRET_KEY")
	if len(jwtSecretKey) < 32 || strings.TrimSpace(jwtSecretKey) == "" {
		return Config{}, fmt.Errorf(
			"ASTERFLOW_JWT_SECRET_KEY must contain at least 32 bytes and not be all whitespace",
		)
	}

	credentialSecretKey := os.Getenv("ASTERFLOW_CREDENTIAL_SECRET_KEY")
	if len(credentialSecretKey) < 32 ||
		strings.TrimSpace(credentialSecretKey) == "" {
		return Config{}, fmt.Errorf(
			"ASTERFLOW_CREDENTIAL_SECRET_KEY must contain at least 32 bytes and not be all whitespace",
		)
	}

	autoseedAdmin := false
	if raw, exists := os.LookupEnv("ASTERFLOW_AUTOSEED_ADMIN"); exists {
		autoseedAdmin, err = strconv.ParseBool(raw)
		if err != nil {
			return Config{}, fmt.Errorf(
				"ASTERFLOW_AUTOSEED_ADMIN must be a boolean",
			)
		}
	}

	adminEmail := strings.TrimSpace(
		os.Getenv("ASTERFLOW_AUTOSEED_ADMIN_EMAIL"),
	)
	adminPassword := os.Getenv("ASTERFLOW_AUTOSEED_ADMIN_PASSWORD")

	if autoseedAdmin && (adminEmail == "" || adminPassword == "") {
		return Config{}, fmt.Errorf(
			"admin email and password are required when ASTERFLOW_AUTOSEED_ADMIN is enabled",
		)
	}

	redisURL := strings.TrimSpace(os.Getenv("ASTERFLOW_REDIS_URL"))
	if redisURL == "" {
		redisURL = "redis://127.0.0.1:25433/0"
	}
	parsedRedis, err := url.Parse(redisURL)
	if err != nil || (parsedRedis.Scheme != "redis" && parsedRedis.Scheme != "rediss") || parsedRedis.Host == "" {
		return Config{}, fmt.Errorf(
			"ASTERFLOW_REDIS_URL must be a redis:// or rediss:// URL",
		)
	}

	runnerURL := os.Getenv("ASTERFLOW_SANDBOX_RUNNER_URL")
	if runnerURL == "" {
		runnerURL = "http://127.0.0.1:8081"
	}

	runnerToken := os.Getenv("ASTERFLOW_SANDBOX_RUNNER_TOKEN")
	if len(runnerToken) < 32 || strings.IndexFunc(runnerToken, unicode.IsSpace) >= 0 {
		return Config{}, fmt.Errorf(
			"ASTERFLOW_SANDBOX_RUNNER_TOKEN must contain at least 32 bytes and no whitespace",
		)
	}

	// PG 迁移固定 vector(1536)，服务和 Worker 使用同一组配置。
	embedKind := strings.TrimSpace(os.Getenv("ASTERFLOW_EMBEDDER_KIND"))
	if embedKind == "" {
		embedKind = "local"
	}
	if embedKind != "local" && embedKind != "openai" {
		return Config{}, fmt.Errorf("invalid ASTERFLOW_EMBEDDER_KIND")
	}
	embedDim := 1536
	if raw := os.Getenv("ASTERFLOW_EMBEDDER_DIM"); raw != "" {
		if n, err := strconv.Atoi(raw); err != nil || n != embedDim {
			return Config{}, fmt.Errorf("ASTERFLOW_EMBEDDER_DIM must match pgvector dimension 1536")
		}
	}
	embedModel := strings.TrimSpace(os.Getenv("ASTERFLOW_EMBEDDER_MODEL"))
	if embedModel == "" {
		embedModel = "text-embedding-3-small"
	}
	embedURL := strings.TrimSpace(os.Getenv("ASTERFLOW_EMBEDDER_BASE_URL"))
	embedKey := strings.TrimSpace(os.Getenv("ASTERFLOW_EMBEDDER_API_KEY"))
	if embedKind == "openai" && (embedURL == "" || embedKey == "") {
		return Config{}, fmt.Errorf("openai embedder requires ASTERFLOW_EMBEDDER_BASE_URL and ASTERFLOW_EMBEDDER_API_KEY")
	}
	rawRoots := os.Getenv("ASTERFLOW_KB_MARKDOWN_ALLOWED_ROOTS")
	if rawRoots == "" {
		rawRoots = "projects"
	}

	// Runner 限制脚本执行时间，平台额外等待容器清理和结果传输。
	const runnerGrace = 30 * time.Second
	executionTimeout := 30 * time.Second
	if raw := os.Getenv("ASTERFLOW_SANDBOX_TIMEOUT"); raw != "" {
		executionTimeout, err = time.ParseDuration(raw)
		if err != nil || executionTimeout <= 0 ||
			executionTimeout > time.Duration(math.MaxInt64)-runnerGrace {
			return Config{}, fmt.Errorf("invalid ASTERFLOW_SANDBOX_TIMEOUT")
		}
	}

	return Config{
		EmbedderKind: embedKind, EmbedderModel: embedModel, EmbedderBaseURL: embedURL, EmbedderAPIKey: embedKey, EmbedderDim: embedDim,
		HTTPAddr:               addr,
		DatabaseURL:            databaseURL,
		JWTSecretKey:           jwtSecretKey,
		CredentialSecretKey:    credentialSecretKey,
		AutoseedAdmin:          autoseedAdmin,
		AutoseedAdminEmail:     adminEmail,
		AutoseedAdminPassword:  adminPassword,
		RedisURL:               redisURL,
		ToolAllowedHosts:       os.Getenv("ASTERFLOW_TOOL_ALLOWED_HOSTS"),
		SandboxRunnerURL:       runnerURL,
		SandboxRunnerToken:     runnerToken,
		KBMarkdownAllowedRoots: splitList(rawRoots),
		SandboxRunnerTimeout:   executionTimeout + runnerGrace,
	}, nil
}

// splitList 将逗号分隔的配置拆成列表，忽略空项并保留顺序。
func splitList(value string) []string {
	var items []string
	for _, part := range strings.Split(value, ",") {
		if item := strings.TrimSpace(part); item != "" {
			items = append(items, item)
		}
	}
	return items
}
