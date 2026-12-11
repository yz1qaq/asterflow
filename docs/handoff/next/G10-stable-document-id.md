# 稳定的来源文档 ID

在 sync.go 的 import 组追加 "crypto/sha256"、"encoding/hex"，在 readDocument 函数之后添加 docID。

```go
// docID 让同一知识库中的同一来源在多次同步时定位到同一行。
func docID(kbID, sourceURI string) string {
	// 用零字节分隔两个字段，保留它们各自的边界。
	sum := sha256.Sum256([]byte(kbID + "\x00" + sourceURI))
	return hex.EncodeToString(sum[:16])
}
```

复制 Final 的字节编码规则。docID 识别数据库记录，DocMeta.Hash 识别内容，DocMeta.ID 交给连接器读取文件。
