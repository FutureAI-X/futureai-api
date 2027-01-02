import { HashRouter, Routes, Route, useLocation } from 'react-router-dom'
import { lazy, Suspense, useEffect, type ComponentType } from 'react'

import { Home } from './pages/Home'
import { Login } from './pages/Login'
import { Pricing } from './pages/Pricing'
import { DashboardLayout } from './pages/dashboard/Layout'
import { Profile } from './pages/dashboard/Profile'
import { Wallet } from './pages/dashboard/Wallet'

// 首页、登录、模型广场和个人资料保持直达，避免关键接口等待第二轮脚本下载。
function lazyPage(load: () => Promise<ComponentType>) {
  return lazy(async () => {
    try {
      return { default: await load() }
    } catch {
      // 弱网或发版后旧页面引用的分包可能已不可用。
      return { default: PageLoadError }
    }
  })
}

function PageLoadError() {
  return (
    <div role="alert" className="p-8 text-center">
      页面加载失败，<button className="underline" onClick={() => window.location.reload()}>刷新重试</button>
    </div>
  )
}

const Docs = lazyPage(() => import('./pages/Docs').then(m => m.Docs))
const ApiKeys = lazyPage(() => import('./pages/dashboard/routes').then(m => m.ApiKeys))
const TaskLogs = lazyPage(() => import('./pages/dashboard/routes').then(m => m.TaskLogs))
const CreditLogs = lazyPage(() => import('./pages/dashboard/routes').then(m => m.CreditLogs))
const AdminUsers = lazyPage(() => import('./pages/admin/routes').then(m => m.AdminUsers))
const AdminVendors = lazyPage(() => import('./pages/admin/routes').then(m => m.AdminVendors))
const AdminEndpoints = lazyPage(() => import('./pages/admin/routes').then(m => m.AdminEndpoints))
const AdminModels = lazyPage(() => import('./pages/admin/routes').then(m => m.AdminModels))
const AdminVendorModels = lazyPage(() => import('./pages/admin/routes').then(m => m.AdminVendorModels))
const AdminCreditLogs = lazyPage(() => import('./pages/admin/routes').then(m => m.AdminCreditLogs))
const AdminTaskLogs = lazyPage(() => import('./pages/admin/routes').then(m => m.AdminTaskLogs))
const AdminApps = lazyPage(() => import('./pages/admin/routes').then(m => m.AdminApps))
const AdminAppReleases = lazyPage(() => import('./pages/admin/routes').then(m => m.AdminAppReleases))

function ScrollToTop() {
  const { pathname } = useLocation()
  useEffect(() => {
    window.scrollTo(0, 0)
  }, [pathname])
  return null
}

function App() {
  return (
    <HashRouter>
      <ScrollToTop />
      <Suspense fallback={<div role="status" className="p-8 text-center">正在加载页面…</div>}>
        <Routes>
          <Route path='/' element={<Home />} />
          <Route path='/login' element={<Login />} />
          <Route path='/pricing' element={<Pricing />} />
          <Route path='/docs' element={<Docs />} />
          <Route path='/docs/:slug' element={<Docs />} />

          {/* 控制台 */}
          <Route path='/dashboard' element={<DashboardLayout />}>
            <Route path='profile' element={<Profile />} />
            <Route path='wallet' element={<Wallet />} />
            <Route path='api-keys' element={<ApiKeys />} />
            <Route path='task-logs' element={<TaskLogs />} />
            <Route path='credit-logs' element={<CreditLogs />} />
            <Route path='admin/users' element={<AdminUsers />} />
            <Route path='admin/endpoints' element={<AdminEndpoints />} />
            <Route path='admin/vendors' element={<AdminVendors />} />
            <Route path='admin/models' element={<AdminModels />} />
            <Route path='admin/vendor-models' element={<AdminVendorModels />} />
            <Route path='admin/credit-logs' element={<AdminCreditLogs />} />
            <Route path='admin/task-logs' element={<AdminTaskLogs />} />
            <Route path='admin/apps' element={<AdminApps />} />
            <Route path='admin/app-releases' element={<AdminAppReleases />} />
          </Route>
        </Routes>
      </Suspense>
    </HashRouter>
  )
}

export default App
