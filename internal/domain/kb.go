package domain

import "time"

type KnowledgeBase struct {
	ID             string    `json:"id"`
	WorkspaceID    string    `json:"workspace_id"`
	Name           string    `json:"name"`
	ChunkingConfig string    `json:"chunking_config"`
	EmbeddingModel string    `json:"embedding_model"`
	Status         string    `json:"status"`
	CreatedBy      string    `json:"created_by"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// ConnectorInstance 保存某个知识库的一处资料来源。
type ConnectorInstance struct {
	ID            string     `json:"id"`
	KbID          string     `json:"kb_id"`
	ConnectorKind string     `json:"connector_kind"`         //eg:"markdown_folder"	告诉程序应使用 Markdown 文件夹连接器
	ConfigJSON    string     `json:"config_json"`            //eg:{"root_path":"/data/docs/after-sales"}	这是一个 Go string，里面保存该连接器需要的配置
	Cursor        string     `json:"cursor"`                 //留给支持增量游标的连接器；Final 的 Markdown 同步通过文档哈希和处理状态判断是否跳过
	LastSyncAt    *time.Time `json:"last_sync_at,omitempty"` //eg:nil   这条记录还没有同步时间。用指针可以区分“没有记录”和一个具体时间
	CreatedAt     time.Time  `json:"created_at"`
}

// KbDocument 保存一篇来源文档在知识库中的同步记录。
type KbDocument struct {
	ID             string     `json:"id"`
	KbID           string     `json:"kb_id"`
	SourceType     string     `json:"source_type"`
	SourceURI      string     `json:"source_uri"`
	Hash           string     `json:"hash"`
	Classification string     `json:"classification"`
	Status         string     `json:"status"`
	IngestedAt     *time.Time `json:"ingested_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

type KbIngestJob struct {
	ID         string     `json:"id"`
	KbID       string     `json:"kb_id"`
	DocID      string     `json:"doc_id"`
	Stage      string     `json:"stage"` // parse / chunk / embed / index / done
	Retries    int        `json:"retries"`
	Error      *string    `json:"error,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}