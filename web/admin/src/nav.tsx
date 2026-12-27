import type { ReactNode } from 'react'
import { ProfileOutlined, ReadOutlined, DashboardOutlined, TeamOutlined, ApartmentOutlined, ApiOutlined, FileTextOutlined, RobotOutlined, CommentOutlined, ToolOutlined, HistoryOutlined } from '@ant-design/icons'
export const NAV_GROUPS = ['工作台', '开发资源', '会话', '管理'] as const

interface NavItem { group: typeof NAV_GROUPS[number]; key: string; path: string; label: string; icon: ReactNode; adminOnly?: boolean }
export const NAV: NavItem[] = [
  { group: '工作台', key: 'system', path: '/', label: '系统状态', icon: <DashboardOutlined /> },
  { group: '工作台', key: 'workspaces', path: '/workspaces', label: '工作空间', icon: <ApartmentOutlined /> },
  { group: '开发资源', key: 'models', path: '/models', label: '模型管理', icon: <ApiOutlined /> },
  { group: '开发资源', key: 'prompts', path: '/prompts', label: '提示词管理', icon: <FileTextOutlined /> },
  { group: '开发资源', key: 'kbs', path: '/kbs', label: '知识库', icon: <ReadOutlined /> },
  { group: '开发资源', key: 'tools', path: '/tools', label: '工具管理', icon: <ToolOutlined /> },
  { group: '开发资源', key: 'skills', path: '/skills', label: '技能管理', icon: <ProfileOutlined /> },
  { group: '开发资源', key: 'agents', path: '/agents', label: 'Agent 管理', icon: <RobotOutlined /> },
  { group: '会话', key: 'chat', path: '/chat', label: '聊天', icon: <CommentOutlined /> },
  { group: '会话', key: 'conversations', path: '/conversations', label: '会话历史', icon: <HistoryOutlined /> },
  { group: '管理', key: 'users', path: '/users', label: '用户管理', icon: <TeamOutlined />, adminOnly: true },
]
