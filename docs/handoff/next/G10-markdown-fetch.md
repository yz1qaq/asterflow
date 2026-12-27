# G10 打开 Markdown 来源文档

学员在 internal/connector/markdown_folder/connector.go 的 fileHash 前添加以下代码。DocMeta.ID 是枚举时得到的路径，成功返回 io.ReadCloser，调用方读完关闭。本步与 Final 的小差异是排除根目录自身，并使用 os.OpenInRoot 限制实际打开的位置。

```go
// 编译时检查 Markdown 来源是否实现了完整的 Connector 接口。
var _ connector.Connector = (*Connector)(nil)

func (c *Connector) FetchDocument(ctx context.Context, docID string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// ListDocuments 把遍历得到的路径存进 ID，直接解析它即可。
	docPath, err := filepath.Abs(docID)
	if err != nil {
		return nil, err
	}
	root, err := filepath.Abs(c.rootPath)
	if err != nil {
		return nil, err
	}

	// 先解析符号链接，再按真实位置判断文档是否属于这个来源。
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	docPath, err = filepath.EvalSymlinks(docPath)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(root, docPath)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return nil, fmt.Errorf("document %q outside connector root or points to root", docID)
	}

	// 调用方还要从文件读取正文，由调用方负责关闭。
	f, err := os.OpenInRoot(root, rel)
	if err != nil {
		return nil, err
	}
	return f, nil
}
```
