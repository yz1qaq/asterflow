# G10 知识库创建与列表 Handler

Service 参数校验已保存。以下为学员下一步，候选通过临时 Go overlay 测试，覆盖四个判空分支、请求体和错误响应。路由、启动装配、数据库及桌面联调待完成。

## internal/platform/kb/service.go

```diff
--- internal/platform/kb/service.go
+++ internal/platform/kb/service.go
@@ -3,4 +3,5 @@
 import (
     "context"
+	"errors"
     "fmt"
     "strings"
@@ -10,4 +11,6 @@
     "github.com/yz1qaq/asterflow/internal/domain"
 )
+
+var ErrInvalidArgument = errors.New("invalid knowledge base argument")

 type Store interface {
@@ -38,11 +41,11 @@
     req.Name = strings.TrimSpace(req.Name)
     if req.Name == "" {
-		return nil, fmt.Errorf("knowledge base name is required")
+		return nil, fmt.Errorf("%w: knowledge base name is required", ErrInvalidArgument)
     }
     if strings.TrimSpace(req.WorkspaceID) == "" {
-		return nil, fmt.Errorf("workspace id is required")
+		return nil, fmt.Errorf("%w: workspace id is required", ErrInvalidArgument)
     }
     if strings.TrimSpace(req.CreatedBy) == "" {
-		return nil, fmt.Errorf("creator id is required")
+		return nil, fmt.Errorf("%w: creator id is required", ErrInvalidArgument)
     }

@@ -71,5 +74,5 @@
     // 列表必须限定到一个明确的工作空间。
     if strings.TrimSpace(workspaceID) == "" {
-		return nil, fmt.Errorf("workspace id is required")
+		return nil, fmt.Errorf("%w: workspace id is required", ErrInvalidArgument)
     }

```

## internal/api/v1/kb.go

```go
package v1

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/yz1qaq/asterflow/internal/api/middleware"
	"github.com/yz1qaq/asterflow/internal/platform/kb"
)

type KBHandler struct {
	service *kb.Service
}

func NewKBHandler(service *kb.Service) *KBHandler {
	return &KBHandler{service: service}
}

func (h *KBHandler) CreateKB(c *gin.Context) {
	var req kb.CreateKBRequest
	if err := decodeJSON(c.Writer, c.Request, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	// 身份和空间取自中间件已经校验的请求上下文。
	ctx := c.Request.Context()
	req.WorkspaceID = middleware.GetWorkspaceIDFromContext(ctx)
	req.CreatedBy = middleware.GetUserIDFromContext(ctx)

	base, err := h.service.CreateKB(ctx, req)
	if err != nil {
		writeKBError(c, err)
		return
	}
	c.JSON(http.StatusCreated, base)
}

func (h *KBHandler) ListKBs(c *gin.Context) {
	ctx := c.Request.Context()
	workspaceID := middleware.GetWorkspaceIDFromContext(ctx)
	bases, err := h.service.ListKBs(ctx, workspaceID)
	if err != nil {
		writeKBError(c, err)
		return
	}
	c.JSON(http.StatusOK, bases)
}

func writeKBError(c *gin.Context, err error) {
	// 参数错误可以告诉调用方具体原因，存储错误保留在服务端。
	if errors.Is(err, kb.ErrInvalidArgument) {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"error": "knowledge base operation failed"})
}
```
