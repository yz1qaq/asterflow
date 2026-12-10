const $ = (id) => document.getElementById(id)
const tabs = {
  flow: '最终版数据流',
  code: '逐段读源码',
  diff: '分支变更',
  lab: '动手验收',
}
const site = location.pathname.startsWith('/learn') ? 'live' : 'reader'
const product = site === 'live' ? location.origin : 'http://127.0.0.1:18765'
const cache = new Map()
const expanded = new Set()
let catalog,
  examples,
  unit,
  activeTab,
  activeStep,
  version = 0,
  labSession,
  timer
let expandedSource = new Set()
let completed = new Set(stored('asterflow.course.completed', []))
function stored(key, fallback) {
  try {
    return JSON.parse(localStorage.getItem(key)) ?? fallback
  } catch {
    return fallback
  }
}
function save(key, value) {
  try {
    localStorage.setItem(key, JSON.stringify(value))
  } catch {}
}
function el(name, attrs, ...children) {
  const node = document.createElement(name)
  for (const [key, value] of Object.entries(attrs || {})) {
    if (value == null) continue
    if (key === 'class') node.className = value
    else if (key.startsWith('on')) node.addEventListener(key.slice(2), value)
    else node.setAttribute(key, String(value))
  }
  node.append(...children.flat().filter((x) => x != null))
  return node
}
function link(name, href, attrs = {}) {
  return el('a', { href, ...attrs }, name)
}
function button(name, fn, attrs = {}) {
  return el('button', { type: 'button', onclick: fn, ...attrs }, name)
}
function section(title, note) {
  return el(
    'div',
    { class: 'panel-title' },
    el('h2', {}, title),
    note ? el('span', {}, note) : null,
  )
}
async function data(file) {
  if (!cache.has(file))
    cache.set(
      file,
      fetch(file)
        .then((r) => {
          if (!r.ok) throw Error('无法读取 ' + file + ' (' + r.status + ')')
          return r.json()
        })
        .catch((e) => {
          cache.delete(file)
          throw e
        }),
    )
  return cache.get(file)
}
function toast(text) {
  $('notice').textContent = text
  clearTimeout(timer)
  timer = setTimeout(() => {
    $('notice').textContent = ''
  }, 2200)
}
function goto(id, tab = 'flow', step = 0) {
  return '#' + id + '/' + tab + (step ? '/' + (step + 1) : '')
}
function pad(n) {
  return String(n).padStart(2, '0')
}
function toggleMenu(open) {
  $('sidebar').classList.toggle('open', open)
  $('shade').hidden = !open
  $('menu').setAttribute('aria-expanded', String(open))
}
function renderNav() {
  const search = $('search').value.toLowerCase().trim()
  const list = []
  catalog.chapters.forEach((title, index) => {
    const group = catalog.lessons.filter(
      (u) =>
        u.chapter === index + 1 &&
        (!search ||
          [u.id, u.title, u.goal, title, u.branch]
            .join(' ')
            .toLowerCase()
            .includes(search)),
    )
    if (!group.length) return
    const block = el(
      'details',
      { class: 'chapter' },
      el('summary', {}, el('span', { class: 'ch-num' }, pad(index + 1)), title),
    )
    block.open = !!search || expanded.has(index + 1)
    block.addEventListener('toggle', () => {
      if (!search && block.isConnected) {
        if (block.open) expanded.add(index + 1)
        else expanded.delete(index + 1)
      }
    })
    for (const u of group) {
      block.append(
        el(
          'a',
          {
            href: goto(u.id),
            class: 'lesson-link',
            'aria-current': unit?.id === u.id ? 'page' : null,
            onclick: () => toggleMenu(false),
          },
          el('span', {}, u.id),
          u.title,
          completed.has(u.id) ? el('em', { 'aria-label': '已学' }, '✓') : null,
        ),
      )
    }
    list.push(block)
  })
  $('chapters').replaceChildren(
    ...(list.length ? list : [el('p', { class: 'hint' }, '没有匹配的课程。')]),
  )
  $('progress-count').textContent =
    completed.size + ' / ' + catalog.lessons.length
  $('progress').value = completed.size
}
function sourcePanel(record) {
  const key = [record.branch, record.file, record.start, record.focus].join('/')
  const wide = expandedSource.has(key)
  const start = wide
    ? 0
    : Math.max(
        0,
        record.focus - record.start - (record.focus === record.start ? 0 : 2),
      )
  const end = wide
    ? record.lines.length
    : Math.min(record.lines.length, start + 8)
  const github =
    catalog.repo +
    '/blob/' +
    record.branch +
    '/' +
    record.file +
    '#L' +
    record.focus
  const pre = el('pre', { 'aria-label': record.file + ' 源码' })
  for (let i = start; i < end; i++) {
    const line = record.lines[i]
    const row = el(
      'span',
      {
        class:
          'source-line' + (i + record.start === record.focus ? ' focus' : ''),
      },
      el(
        'span',
        { class: 'ln', 'aria-hidden': 'true' },
        String(record.start + i),
      ),
    )
    for (const part of line.split(
      /\b(func|type|return|if|for|range|switch|case|defer|var|nil|err|select)\b/,
    )) {
      row.append(
        /^(func|type|return|if|for|range|switch|case|defer|var|nil|err|select)$/.test(
          part,
        )
          ? el('span', { class: 'kw' }, part)
          : part,
      )
    }
    pre.append(row)
  }
  const panel = el(
    'div',
    { class: 'source' },
    el(
      'div',
      { class: 'source-meta' },
      el('span', { class: 'mono' }, record.file + ' · L' + record.focus),
      link('GitHub ↗', github, { target: '_blank', rel: 'noopener' }),
    ),
    pre,
  )
  if (record.lines.length > 8)
    panel.append(
      button(
        wide ? '收起函数 ↑' : '完整函数 · ' + record.lines.length + ' 行 ↓',
        () => {
          if (wide) expandedSource.delete(key)
          else expandedSource.add(key)
          const next = sourcePanel(record)
          panel.replaceWith(next)
          next.querySelector('button')?.focus({ preventScroll: true })
        },
        { class: 'src-toggle', 'aria-expanded': String(wide) },
      ),
    )
  return panel
}
function inspector(r) {
  const body = el(
    'div',
    { class: 'body' },
    el('h3', {}, r.label),
    el('p', {}, r.note),
  )
  const source = el('div', {}, sourcePanel(r))
  if (r.parts?.length) {
    const annotations = el('ul', {
      class: 'annotations',
      'aria-label': '关键语句',
    })
    for (const part of r.parts) {
      const jump = button(
        'L' + part.line,
        () => {
          source.replaceChildren(sourcePanel({ ...r, focus: part.line }))
        },
        { class: 'line-jump', 'aria-label': '定位到第 ' + part.line + ' 行' },
      )
      annotations.append(el('li', {}, jump, el('span', {}, part.meaning)))
    }
    body.append(annotations)
  }
  return el('article', { class: 'inspector enter' }, body, source)
}
function flowView() {
  const rail = el('ol', { class: 'rail', 'aria-label': '后端调用顺序' })
  let current = unit.flow[activeStep] || unit.flow[0]
  unit.flow.forEach((n, i) =>
    rail.append(
      el(
        'li',
        {},
        button(
          '',
          () => {
            if (n !== current) location.hash = goto(unit.id, 'flow', i)
          },
          { 'aria-pressed': String(n === current) },
        ),
      ),
    ),
  )
  unit.flow.forEach((n, i) =>
    rail.children[i].firstChild.append(
      el('span', { class: 'dot' }, pad(i + 1)),
      el('span', {}, el('strong', {}, n.label), el('small', {}, n.symbol)),
    ),
  )
  return el(
    'section',
    {},
    section('请求怎样经过后端', unit.flow.length + ' 个代码位置'),
    el(
      'div',
      { class: 'gesture' },
      el(
        'div',
        {},
        el('span', { class: 'small-label' }, '操作入口'),
        el('strong', {}, unit.gesture),
      ),
      el('code', {}, unit.route),
    ),
    el('div', { class: 'flow-grid' }, rail, inspector(current)),
    el(
      'div',
      { class: 'sample' },
      el('span', { class: 'small-label' }, '跟着一份数据读'),
      el('p', {}, unit.sample),
    ),
  )
}
function codeView() {
  return el(
    'section',
    {},
    section('本课实现', unit.branch),
    el('div', { class: 'code-layout' }, unit.course.map(inspector)),
  )
}
function describeChange(path) {
  const teaching = unit.course.find((x) => x.file === path)
  if (teaching) return teaching.note
  if (/_test\.go$|\.test\.[tj]sx?$/.test(path))
    return '这个文件提供可执行的验收条件。读测试输入、预期返回和错误分支，可对照本课命令验证。'
  if (path.endsWith('.sql'))
    return '迁移或查询定义持久化边界。核对事务操作、键约束、读写条件和返回字段。'
  if (path.startsWith('web/'))
    return '管理端的配套变更。最终版数据流页从用户操作和对应的服务端入口开始。'
  if (/(go\.(mod|sum)|package(-lock)?\.json)$/.test(path))
    return '这份清单记录构建或测试使用的依赖。行首加减号标出本课引入、更新或移除的条目。'
  return unit.goal
}
async function diffView() {
  const owner = unit
  const [patches, guides] = await Promise.all([
    data('data/' + unit.id + '-diff.json'),
    data('data/' + unit.id + '-guide.json'),
  ])
  const select = el('select', {
    class: 'file-select',
    'aria-label': '选择变更文件',
  })
  const detail = el('p', { class: 'hint' }),
    pre = el('pre', { class: 'diffbox', tabindex: 0 })
  const parts = el('select', {
    id: 'segment-select',
    class: 'file-select',
    'aria-label': '选择代码段',
  })
  const meaning = el('p', { class: 'segment-meaning' })
  let selectedLine
  function showPart() {
    const part = guides[Number(select.value)][Number(parts.value)]
    meaning.textContent = part.note
    selectedLine?.classList.remove('selected-line')
    selectedLine = pre.children[part.row]
    if (selectedLine) {
      selectedLine.classList.add('selected-line')
      pre.scrollTop = Math.max(0, selectedLine.offsetTop - 20)
    }
  }
  owner.files.forEach((file, i) =>
    select.append(
      el(
        'option',
        { value: i },
        file.path + '   +' + file.added + ' / −' + file.removed,
      ),
    ),
  )
  let initial = owner.files.findIndex((f) =>
    owner.course.some((n) => n.file === f.path),
  )
  select.value = String(initial < 0 ? 0 : initial)
  function showFile() {
    const i = Number(select.value),
      f = owner.files[i]
    if (!f) return
    detail.textContent = describeChange(f.path)
    pre.replaceChildren(
      ...patches[i]
        .trimEnd()
        .split('\n')
        .map((l) =>
          el(
            'span',
            {
              class: l.startsWith('@@')
                ? 'hunk'
                : l.startsWith('+++') || l.startsWith('---')
                  ? 'diffmeta'
                  : l.startsWith('+')
                    ? 'plus'
                    : l.startsWith('-')
                      ? 'minus'
                      : '',
            },
            l || ' ',
          ),
        ),
    )
    parts.replaceChildren(
      ...guides[i].map((part, index) =>
        el('option', { value: index }, part.label + ' · L' + part.line),
      ),
    )
    showPart()
  }
  select.addEventListener('change', showFile)
  parts.addEventListener('change', showPart)
  showFile()
  const adds = owner.files.reduce((s, f) => s + f.added, 0),
    cancels = owner.files.reduce((s, f) => s + f.removed, 0)
  return el(
    'section',
    {},
    section('本课的 Git 差异', owner.files.length + ' 个文件'),
    el(
      'div',
      { class: 'controls' },
      el(
        'code',
        { class: 'cmd' },
        'git diff ' + unit.base + '..' + unit.branch,
      ),
    ),
    select,
    el(
      'div',
      { class: 'run-stats' },
      '+' + adds + ' 行',
      '−' + cancels + ' 行',
    ),
    detail,
    el('label', { class: 'small-label', for: 'segment-select' }, '逐段导读'),
    parts,
    meaning,
    pre,
  )
}
async function api(path, auth, workspace, body) {
  const headers = {}
  if (auth) headers.Authorization = 'Bearer ' + auth
  if (workspace) headers['X-Workspace-ID'] = workspace
  if (body) headers['Content-Type'] = 'application/json'
  const response = await fetch('/api/v1/' + path, {
    method: body ? 'POST' : 'GET',
    headers,
    body: body ? JSON.stringify(body) : undefined,
    signal: AbortSignal.timeout(20000),
  })
  if (!response.ok)
    throw Error(
      'HTTP ' + response.status + ' · ' + (await response.text()).slice(0, 300),
    )
  return response.json()
}
async function readChat(agent, token, workspace, input, display) {
  const response = await fetch(
    '/stream/agents/' + encodeURIComponent(agent) + '/chat',
    {
      method: 'POST',
      headers: {
        Authorization: 'Bearer ' + token,
        'X-Workspace-ID': workspace,
        'Content-Type': 'application/json',
        Accept: 'text/event-stream',
      },
      body: JSON.stringify(input),
      signal: AbortSignal.timeout(60000),
    },
  )
  if (!response.ok)
    throw Error(
      'HTTP ' + response.status + ' · ' + (await response.text()).slice(0, 300),
    )
  const reader = response.body.pipeThrough(new TextDecoderStream()).getReader()
  let pending = '',
    finished = false
  try {
    for (;;) {
      const { value, done } = await reader.read()
      pending += value || ''
      const lines = pending.split('\n')
      pending = lines.pop()
      if (done && pending) lines.push(pending)
      for (const line of lines) {
        if (!line.startsWith('data:')) continue
        const event = JSON.parse(line.slice(5))
        display(event)
        if (event.type === 'error') throw Error(event.text || '运行时返回错误')
        if (event.type === 'done') finished = true
      }
      if (done) break
    }
    if (!finished) throw Error('连接已关闭，缺少 done 事件。')
  } finally {
    reader.releaseLock()
  }
}
function experiment() {
  const box = el('div', { class: 'lab paper' }, el('h2', {}, '在线实验'))
  if (site !== 'live') {
    box.append(
      el(
        'p',
        { class: 'hint' },
        '启动项目后，可在运行中的课堂修改请求，查看后端返回的业务数据和试跑记录。',
      ),
      link('打开在线实验 ↗', product + '/learn/' + goto(unit.id, 'lab')),
    )
    return box
  }
  const select = el('select', { 'aria-label': '选择业务样例' })
  examples.forEach((s) => select.append(el('option', { value: s.id }, s.title)))
  const args = el('textarea', { 'aria-label': '请求 JSON', spellcheck: false })
  const out = el('pre', { role: 'status' }, '等待提交请求。')
  const transcript = el('ol', {
    class: 'transcript',
    'aria-label': '后端实时事件',
  })
  const details = el('details', {}, el('summary', {}, '课堂登录信息'))
  const email = el('input', {
    type: 'email',
    'aria-label': '课堂邮箱',
    value: 'teacher@asterflow.local',
    autocomplete: 'username',
  })
  const passwd = el('input', {
    type: 'password',
    'aria-label': '课堂密码',
    placeholder: '默认课堂密码',
    autocomplete: 'current-password',
  })
  details.append(
    el('label', {}, '邮箱 ', email),
    el('label', {}, ' 密码 ', passwd),
    el('p', {}, '本机默认课堂密码为 admin12345。已登录管理台时使用当前身份。'),
  )
  let sample
  function choose() {
    sample = examples.find((s) => s.id === select.value)
    args.value = JSON.stringify(sample.input, null, 2)
    out.textContent = '等待提交请求。'
    transcript.replaceChildren()
  }
  select.addEventListener('change', choose)
  choose()
  const run = button(
    '运行请求',
    async () => {
      const selected = sample
      run.disabled = true
      select.disabled = true
      out.textContent = '正在调用后端…'
      transcript.replaceChildren()
      try {
        const input = JSON.parse(args.value)
        if (!input || typeof input !== 'object' || Array.isArray(input))
          throw Error('输入需要是一个 JSON 对象。')
        const session = stored('asterflow-auth', {})?.state
        let token = session?.token || labSession
        if (!token) {
          token = (
            await api('auth/login', null, null, {
              email: email.value,
              password: passwd.value || 'admin12345',
            })
          ).token
          labSession = token
        }
        const ws = (await api('workspaces', token)).find(
          (w) => w.name === selected.workspace,
        )
        if (!ws) throw Error('当前账号无法访问 ' + selected.workspace)
        if (selected.mode === 'chat') {
          const agent = (await api('agents', token, ws.id)).find(
            (a) => a.name === selected.agent,
          )
          if (!agent) throw Error('空间缺少预置 Agent ' + selected.agent)
          let conversation = '',
            answer = '',
            status = ''
          await readChat(agent.id, token, ws.id, input, (event) => {
            if (event.type === 'started')
              conversation = event.data.conversation_id
            if (event.type === 'answer_delta') answer += event.text || ''
            if (event.type === 'done') status = event.data?.status || 'done'
            const label =
              event.type === 'tool_call'
                ? event.text
                : event.type === 'tool_result'
                  ? event.data
                  : ''
            const detail = el(
              'details',
              {},
              el(
                'summary',
                {},
                el('strong', {}, event.type),
                label ? ' · ' + label : '',
              ),
              el('pre', {}, JSON.stringify(event, null, 2)),
            )
            transcript.append(el('li', {}, detail))
            out.textContent = [
              '会话 ' + conversation,
              '状态 ' + (status || '运行中'),
              answer,
            ]
              .filter(Boolean)
              .join('\n')
          })
          return
        }
        const tool = (await api('tools', token, ws.id)).find(
          (t) => t.name === selected.tool,
        )
        if (!tool) throw Error('空间缺少预置工具 ' + selected.tool)
        const result = await api(
          'tools/' + encodeURIComponent(tool.id) + '/test',
          token,
          ws.id,
          { input },
        )
        let output = result.output
        try {
          output = JSON.parse(output)
        } catch {}
        out.textContent = JSON.stringify(
          {
            status: result.status,
            workspace: ws.name,
            tool: tool.name,
            tool_version_id: result.tool_version_id,
            run_id: result.id,
            latency_ms: result.latency_ms,
            ...(result.error ? { error: result.error } : { output }),
          },
          null,
          2,
        )
      } catch (e) {
        labSession = null
        out.textContent = e.message
      } finally {
        run.disabled = false
        select.disabled = false
      }
    },
    { class: 'primary' },
  )
  box.append(
    el('div', { class: 'lab-actions' }, select),
    el('p', {}, el('label', {}, '请求参数', args)),
    details,
    run,
    out,
    transcript,
  )
  return box
}
function labView() {
  return el(
    'section',
    {},
    section('在分支上验收', unit.branch),
    el(
      'div',
      { class: 'paper' },
      el('h3', {}, '运行命令'),
      el('code', { class: 'cmd' }, 'git switch ' + unit.branch),
      el('code', { class: 'cmd' }, unit.command),
      el('h3', {}, '观察结果'),
      el('p', { class: 'hint' }, unit.check),
    ),
    experiment(),
  )
}
async function render() {
  const current = ++version
  const parts = location.hash.slice(1).split('/')
  const id = catalog.lessons.find((u) => u.id === parts[0])?.id || '01'
  const next = await data('data/' + id + '.json')
  if (current !== version) return
  if (unit?.id !== id) {
    expanded.add(next.chapter)
    expandedSource = new Set()
  }
  unit = next
  activeTab = Object.hasOwn(tabs, parts[1]) ? parts[1] : 'flow'
  activeStep = Math.max(
    0,
    Math.min(unit.flow.length - 1, parseInt(parts[2] || '1', 10) - 1 || 0),
  )
  document.title = unit.title + ' · AsterFlow 课程手册'
  renderNav()
  const branch = 'git switch ' + unit.branch
  const branchBar = el(
    'div',
    { class: 'branchbar' },
    el('span', { class: 'branch-icon', 'aria-hidden': 'true' }, '⑂'),
    el('code', {}, branch),
    button(
      '复制',
      async () => {
        try {
          await navigator.clipboard.writeText(branch)
          toast('已复制切换命令')
        } catch {
          toast('命令可在左侧选中复制')
        }
      },
      { class: 'copy', 'aria-label': '复制分支命令' },
    ),
  )
  const nav = el(
    'nav',
    { class: 'tabs', 'aria-label': '本课内容' },
    Object.entries(tabs).map(([key, name]) =>
      link(name, goto(id, key), {
        'aria-current': key === activeTab ? 'page' : null,
      }),
    ),
  )
  const content =
    activeTab === 'flow'
      ? flowView()
      : activeTab === 'code'
        ? codeView()
        : activeTab === 'diff'
          ? await diffView()
          : labView()
  if (current !== version) return
  const n = Number(id)
  const mark = button(
    completed.has(id) ? '✓ 已学完' : '标记已学完',
    () => {
      if (completed.has(id)) completed.delete(id)
      else completed.add(id)
      save('asterflow.course.completed', [...completed])
      render().catch(showError)
    },
    { class: 'quiet', 'aria-pressed': String(completed.has(id)) },
  )
  $('content').replaceChildren(
    el(
      'div',
      { class: 'crumb' },
      el('span', { class: 'mono' }, 'LESSON ' + id),
      el('span', { class: 'slash' }, '/'),
      catalog.chapters[unit.chapter - 1],
    ),
    el('h1', {}, unit.title),
    el('p', { class: 'goal' }, unit.goal),
    branchBar,
    nav,
    content,
    el(
      'footer',
      { class: 'unitnav' },
      n > 1 ? link('← ' + pad(n - 1) + ' 上一节', goto(pad(n - 1))) : null,
      mark,
      n < catalog.lessons.length
        ? link('下一节 ' + pad(n + 1) + ' →', goto(pad(n + 1)))
        : null,
    ),
  )
  $('content').setAttribute('aria-busy', 'false')
}
function showError(err) {
  $('content').replaceChildren(
    el('p', {}, '课程加载失败。' + err.message),
    button('重试', () => location.reload(), { class: 'quiet' }),
  )
  $('content').setAttribute('aria-busy', 'false')
}
$('theme').onclick = () => {
  const mode =
    document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark'
  document.documentElement.dataset.theme = mode
  save('asterflow.course.theme', mode)
}
document.documentElement.dataset.theme = stored(
  'asterflow.course.theme',
  matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light',
)
$('menu').onclick = () => toggleMenu(!$('sidebar').classList.contains('open'))
$('shade').onclick = () => toggleMenu(false)
$('search').addEventListener('input', renderNav)
document.addEventListener('keydown', (e) => {
  if (e.key === 'Escape') toggleMenu(false)
  if (e.key === '/' && !/INPUT|TEXTAREA|SELECT/.test(e.target.tagName)) {
    e.preventDefault()
    if (matchMedia('(max-width:760px)').matches) toggleMenu(true)
    $('search').focus()
  }
})
$('console').href = product + '/'
window.addEventListener('hashchange', () => {
  const next = location.hash.slice(1).split('/')[0]
  if (unit && next !== unit.id) window.scrollTo(0, 0)
  render().catch(showError)
})
try {
  ;[catalog, examples] = await Promise.all([
    data('catalog.json'),
    data('scenarios.json'),
  ])
  $('totals').textContent =
    catalog.chapters.length + ' 章 · ' + catalog.lessons.length + ' 节'
  await render()
} catch (err) {
  showError(err)
}
