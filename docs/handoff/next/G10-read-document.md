# G10 同步时读取单篇正文

候选，等待学员在 internal/platform/kb/sync.go 保存。对照 Final 的 syncConnector 循环，将取句柄、限长读取和关闭这一段提为私有函数。后续同步循环传入 DocMeta.ID。 临时副本验证枚举后读取、10 MiB 上限和超限 1 字节。

```go
package kb

import (
	"context"
	"fmt"
	"io"

	"github.com/yz1qaq/asterflow/internal/connector"
)

const maxDocumentBytes = 10 << 20 // 10 MiB

func readDocument(ctx context.Context, conn connector.Connector, docID string) ([]byte, error) {
	rc, err := conn.FetchDocument(ctx, docID)
	if err != nil {
		return nil, fmt.Errorf("fetch document %s: %w", docID, err)
	}

	// 多读一个字节，用来区分“刚好达到上限”和“超过上限”。
	content, readErr := io.ReadAll(io.LimitReader(rc, maxDocumentBytes+1))
	// 每篇读完就关闭，即使读取失败也要释放句柄。
	closeErr := rc.Close()
	if readErr != nil {
		return nil, fmt.Errorf("read document %s: %w", docID, readErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close document %s: %w", docID, closeErr)
	}
	if len(content) > maxDocumentBytes {
		return nil, fmt.Errorf("document %s exceeds %d bytes", docID, maxDocumentBytes)
	}
	return content, nil
}
```
