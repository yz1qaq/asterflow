import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { Button, Empty, Input, Pagination, Spin, Typography } from 'antd'
import { MenuFoldOutlined, MenuUnfoldOutlined, SearchOutlined } from '@ant-design/icons'
import './ResourceBrowser.css'

export function ResourceHeading({ id, title, workspaceID, role }: {
  id: string; title: string; workspaceID?: string; role?: string
}) {
  return <div className="page-heading resource-heading">
    <Typography.Title id={id} level={2}>{title}</Typography.Title>
    {workspaceID && <div className="resource-scope" aria-label={`${title}当前空间`}>
      <span>当前空间</span>
      <Typography.Text title={workspaceID} copyable={{ text: workspaceID }}>{workspaceID.slice(0, 8)}</Typography.Text>
      {role && <span className="resource-role">{role}</span>}
    </div>}
  </div>
}

interface ResourceItem { id: string; name: string; description?: string }

interface ResourceBrowserProps {
  label: string
  items: ResourceItem[]
  selectedId?: string | null
  onSelect: (id: string) => void
  pageSize: number
  emptyText: string
  loading?: boolean
  actions?: ReactNode
  children?: ReactNode
}

export function ResourceBrowser({ label, items, selectedId, onSelect, pageSize, emptyText,
  loading, actions, children }: ResourceBrowserProps) {
  const [query, setQuery] = useState('')
  const [page, setPage] = useState(1)
  const [folded, setFolded] = useState(false)
  const listId = useId()
  const previousSelection = useRef(selectedId)
  const term = query.trim().toLowerCase()
  const filtered = term ? items.filter(item => [item.name, item.id, item.description ?? '']
    .some(value => value.toLowerCase().includes(term))) : items
  const visiblePage = Math.min(page, Math.max(1, Math.ceil(filtered.length / pageSize)))
  const start = (visiblePage - 1) * pageSize

  useEffect(() => {
    // A new resource can be selected by a create dialog outside the directory.
    // Reveal it once. Typing in the filter keeps the current inspector and its drafts.
    if (!selectedId || previousSelection.current === selectedId) return
    const index = items.findIndex(item => item.id === selectedId)
    if (index < 0) return
    previousSelection.current = selectedId
    const match = filtered.findIndex(item => item.id === selectedId)
    if (match < 0) setQuery('')
    setPage(Math.floor((match < 0 ? index : match) / pageSize) + 1)
  }, [selectedId, items, filtered, pageSize])

  const toggle = folded ? `展开${label}目录` : `收起${label}目录`
  return <div className="resource-browser" data-folded={folded}>
    <aside className="resource-directory" aria-label={`${label}目录`}>
      <div className="resource-directory-heading">
        {!folded && <h3>{label}目录 <span>{items.length}</span></h3>}
        <Button size="small" type="text" title={toggle} aria-label={toggle} aria-controls={listId}
          aria-expanded={!folded} icon={folded ? <MenuUnfoldOutlined /> : <MenuFoldOutlined />}
          onClick={() => setFolded(!folded)} />
      </div>
      <div id={listId} hidden={folded}>
        <Input size="small" allowClear prefix={<SearchOutlined />} value={query}
          placeholder={`搜索${label}`} aria-label={`搜索${label}`}
          onChange={event => { setQuery(event.target.value); setPage(1) }} />
        <div className="resource-list" aria-busy={!!loading}>
          {filtered.slice(start, start + pageSize).map(item =>
            <button key={item.id} type="button" className="resource-choice" aria-pressed={item.id === selectedId}
              title={item.name} onClick={() => onSelect(item.id)}>
              <strong>{item.name}</strong>
              {item.description && <span>{item.description}</span>}
            </button>)}
          {!filtered.length && <div className="resource-no-match" role="status">{loading ? <Spin size="small" /> : term ? '没有匹配的记录' : emptyText}</div>}
        </div>
        {filtered.length > pageSize && <Pagination size="small" simple={{ readOnly: true }} current={visiblePage}
          pageSize={pageSize} total={filtered.length} showSizeChanger={false} onChange={setPage} />}
        {actions && <div className="resource-actions">{actions}</div>}
      </div>
    </aside>
    <div className="resource-inspector">
      {children || <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={loading ? '正在加载' : emptyText} />}
    </div>
  </div>
}
