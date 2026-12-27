import { lazy, Suspense, useEffect } from 'react'
import { Redirect, Route, Switch, useLocation } from 'wouter'
import { AppLayout } from '@/components/AppLayout'
import { SystemStatusPage } from '@/pages/SystemStatusPage'
import { useAuthStore } from '@/store/authStore'
import { NAV } from '@/nav'
const ModelsPage = lazy(() => import('@/pages/ModelsPage').then(module => ({ default: module.ModelsPage })))
const PromptsPage = lazy(() => import('@/pages/PromptsPage').then(module => ({ default: module.PromptsPage })))
const SkillsPage = lazy(() => import('@/pages/SkillsPage').then(module => ({ default: module.SkillsPage })))
const KBsPage = lazy(() => import('@/pages/KBsPage').then(module => ({ default: module.KBsPage })))
const ToolsPage = lazy(() => import('@/pages/ToolsPage').then(module => ({ default: module.ToolsPage })))
const AgentsPage = lazy(() => import('@/pages/AgentsPage').then(module => ({ default: module.AgentsPage })))
const ChatPage = lazy(() => import('@/pages/ChatPage').then(module => ({ default: module.ChatPage })))
const ConversationsPage = lazy(() => import('@/pages/ConversationsPage').then(module => ({ default: module.ConversationsPage })))
const WorkspacesPage = lazy(() => import('@/pages/WorkspacesPage').then(module => ({ default: module.WorkspacesPage })))
const UsersPage = lazy(() => import('@/pages/UsersPage').then(module => ({ default: module.UsersPage })))
const LoginPage = lazy(() => import('@/pages/LoginPage').then(module => ({ default: module.LoginPage })))

export default function App() {
  const [location] = useLocation()
  useEffect(() => {
    const label = location === '/login' ? '登录' : NAV.find(item => item.path === location || (item.path !== '/' && location.startsWith(item.path + '/')))?.label ?? '系统状态'
    document.title = `${label} · AsterFlow`
  }, [location])
  const expiresAt = useAuthStore(state => state.expiresAt)
  const logout = useAuthStore(state => state.logout)
  useEffect(() => {
    if (!expiresAt) return
    const remaining = Date.parse(expiresAt) - Date.now()
    if (!(remaining > 0)) { logout(); return }
    const timer = window.setTimeout(logout, Math.min(remaining, 2_147_483_647))
    return () => window.clearTimeout(timer)
  }, [expiresAt, logout])

  const loading = <div role="status" className="route-loading">正在加载页面…</div>
  return <Switch>
    <Route path="/login"><Suspense fallback={loading}><LoginPage /></Suspense></Route>
    <Route>
      <AppLayout><Suspense fallback={loading}><Switch>
        <Route path="/workspaces" component={WorkspacesPage} />
        <Route path="/models" component={ModelsPage} />
        <Route path="/prompts" component={PromptsPage} />
        <Route path="/kbs/:kbID">{params => <KBsPage kbID={params.kbID} />}</Route>
        <Route path="/kbs"><KBsPage /></Route>
        <Route path="/skills/:skillID">{params => <SkillsPage skillID={params.skillID} />}</Route>
        <Route path="/skills"><SkillsPage /></Route>
        <Route path="/tools" component={ToolsPage} />
        <Route path="/agents" component={AgentsPage} />
        <Route path="/chat" component={ChatPage} />
        <Route path="/conversations" component={ConversationsPage} />
        <Route path="/users" component={UsersPage} />
        <Route path="/" component={SystemStatusPage} />
        <Route><Redirect to="/" /></Route>
      </Switch></Suspense></AppLayout>
    </Route>
  </Switch>
}
