import { useState } from 'react'
import { Alert, Button, Input, Space, Typography } from 'antd'
import { SearchOutlined } from '@ant-design/icons'
import { useMutation } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { searchKB, type KBSearchMode } from '@/api/kb'

const modes = [
  { mode: 'bm25', label: '关键词' },
  { mode: 'vector', label: '向量' },
  { mode: 'hybrid', label: '混合' },
] as const satisfies ReadonlyArray<{ mode: KBSearchMode; label: string }>

function failureMessage(error: unknown) {
  if (isAxiosError(error)) {
    if (error.response?.status === 403) return '当前角色无权检索。'
    if (error.response?.status === 404) return '当前空间中找不到该知识库。'
  }
  return '检索失败，请重新提交。'
}

export function KBSearchPanel({ workspaceID, kbID, onForbidden }: {
  workspaceID: string; kbID: string; onForbidden: () => void
}) {
  const [question, setQuestion] = useState('')
  const search = useMutation({
    retry: false,
    mutationFn: async (query: string) => {
      // 同一问题、相同返回数量，让三列只在检索方式上有差异。
      const results = await Promise.allSettled(modes.map(({ mode }) => searchKB(workspaceID, kbID, query, mode)))
      return results
    },
    onSuccess: results => {
      if (results.some(r => r.status === 'rejected' && isAxiosError(r.reason) && r.reason.response?.status === 403)) {
        onForbidden()
      }
    },
  })
  return <section aria-label="知识库检索">
    <form onSubmit={event => {
      event.preventDefault()
      if (question.trim() && !search.isPending) search.mutate(question.trim())
    }}>
      <Space.Compact style={{ width: '100%' }}>
        <Input aria-label="检索问题" value={question} onChange={e => setQuestion(e.target.value)}
          disabled={search.isPending} placeholder="输入问题，对比同一知识库的检索结果" />
        <Button type="primary" htmlType="submit" icon={<SearchOutlined />}
          disabled={!question.trim()} loading={search.isPending}>对比检索</Button>
      </Space.Compact>
    </form>
    {search.isPending && <p role="status">正在检索…</p>}
    {search.data && <>
      <p className="kb-search-caption">检索结果 · {search.variables}</p>
      <div className="kb-search-columns">
        {modes.map(({ mode, label }, i) => {
          const result = search.data[i]
          return <section key={mode} aria-label={label + '结果'} className="kb-search-column">
            <h4>{label} <small>{mode}</small></h4>
            {result.status === 'rejected' ? <Alert type="error" showIcon message={failureMessage(result.reason)} />
              : !result.value.length ? <p>没有命中片段</p>
              : <ol>{result.value.map(hit => <li key={hit.chunk_id}>
                <span className="kb-search-score">得分 {hit.score.toFixed(4)}</span>
                <Typography.Paragraph ellipsis={{ rows: 4, expandable: true, symbol: '展开' }}>{hit.text}</Typography.Paragraph>
                <details><summary>片段来源</summary><div>文档 ID <code>{hit.doc_id}</code></div>
                  <div>片段 ID <code>{hit.chunk_id}</code></div></details>
              </li>)}</ol>}
          </section>
        })}
      </div>
    </>}
  </section>
}
