import { useState, type ReactNode } from 'react'
import { Avatar } from 'antd'
import { LoginOutlined, LogoutOutlined, MenuFoldOutlined, MenuUnfoldOutlined } from '@ant-design/icons'
import { Link, useLocation } from 'wouter'
import { useQueryClient } from '@tanstack/react-query'
import { useAuthStore } from '@/store/authStore'
import { NAV, NAV_GROUPS } from '@/nav'
import { Brand } from './Brand'

const sidebarPreference = 'asterflow-sidebar-collapsed'

function initialCollapsed() {
  try {
    const saved = localStorage.getItem(sidebarPreference)
    if (saved !== null) return saved === 'true'
  } catch {
    // Storage may be disabled. The control still works for this session.
  }
  return window.matchMedia('(max-width: 960px)').matches
}

export function AppLayout({ children }: { children: ReactNode }) {
  const [location, navigate] = useLocation()
  const [collapsed, setCollapsed] = useState(initialCollapsed)
  const { token, user, logout } = useAuthStore()
  const queryClient = useQueryClient()
  const toggleLabel = collapsed ? '展开导航' : '折叠导航'

  function toggleSidebar() {
    setCollapsed(!collapsed)
    try {
      localStorage.setItem(sidebarPreference, String(!collapsed))
    } catch {
      // The sidebar state also lives in React when persistence is unavailable.
    }
  }

  function onLogout() {
    logout()
    queryClient.clear()
    navigate('/login')
  }

  return <div className="app-shell console-layout" data-collapsed={collapsed}>
    <a href="#main-content" className="skip-link">跳转到主要内容</a>
    <aside className="console-sidebar" aria-label="控制台侧栏">
      <Link href="/" className="console-brand" aria-label="AsterFlow 首页" title="AsterFlow 首页"><Brand /></Link>
      <nav className="console-nav" aria-label="主导航" id="primary-navigation">
        {NAV_GROUPS.map(group => {
          const items = NAV.filter(item => item.group === group && (!item.adminOnly || user?.role === 'admin'))
          if (!items.length) return null
          return <div className="console-nav-group" key={group} role="group" aria-label={group}>
            <div className="console-group-name" aria-hidden="true">{group}</div>
            {items.map(item => <Link key={item.key} href={item.path} className="console-nav-link"
              aria-label={item.label} title={collapsed ? item.label : undefined}
              aria-current={location === item.path ? 'page' : item.path !== '/' && location.startsWith(item.path + '/') ? 'location' : undefined}>
              <span className="console-icon" aria-hidden="true">{item.icon}</span>
              <span className="console-link-text">{item.label}</span>
            </Link>)}
          </div>
        })}
      </nav>
      <div className="console-sidebar-footer">
        <button type="button" className="console-toggle" aria-label={toggleLabel} title={toggleLabel}
          aria-controls="primary-navigation" aria-expanded={!collapsed} onClick={toggleSidebar}>
          {collapsed ? <MenuUnfoldOutlined /> : <MenuFoldOutlined />}
          <span className="console-link-text">{toggleLabel}</span>
        </button>
        {token && user ? <div className="console-account">
          <Avatar size={30} className="console-avatar" aria-hidden="true">{Array.from(user.name || user.email)[0]?.toUpperCase()}</Avatar>
          <div className="console-account-name"><strong title={user.email}>{user.name || user.email}</strong>
            <small>{user.role === 'admin' ? '管理员' : '普通用户'}</small></div>
          <button type="button" className="console-account-action" aria-label="退出登录" title="退出登录" onClick={onLogout}><LogoutOutlined /></button>
        </div> : <Link className="console-login" href="/login" aria-label="登录" title="登录">
          <LoginOutlined /><span className="console-link-text">登录</span>
        </Link>}
      </div>
    </aside>
    <main className="app-page-surface console-main" id="main-content" tabIndex={-1}>
      {children}
    </main>
  </div>
}
