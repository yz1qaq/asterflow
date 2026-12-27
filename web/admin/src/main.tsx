import React from 'react'
import ReactDOM from 'react-dom/client'
import { App as AntApp, ConfigProvider } from 'antd'
import zhCN from 'antd/locale/zh_CN'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import App from './App'
import 'antd/dist/reset.css'
import './styles.css'

const queryClient = new QueryClient({
  defaultOptions: { queries: { retry: 1, refetchOnWindowFocus: false } },
})

ReactDOM.createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <ConfigProvider locale={zhCN} theme={{ token: { colorPrimary: '#3359cc', colorInfo: '#3359cc', colorSuccess: '#287956', colorText: '#202632', colorTextSecondary: '#596477', colorBorder: '#dce1e8', borderRadius: 6, controlHeight: 32, fontSize: 14, fontFamily: '-apple-system, BlinkMacSystemFont, Segoe UI, PingFang SC, Microsoft YaHei, sans-serif' } }}>
      <QueryClientProvider client={queryClient}>
        <AntApp><App /></AntApp>
      </QueryClientProvider>
    </ConfigProvider>
  </React.StrictMode>,
)
