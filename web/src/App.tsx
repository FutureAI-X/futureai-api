import { Navigate, Routes, Route, useLocation } from 'react-router-dom'
import { lazy, useEffect, type ComponentType } from 'react'

import { Home } from './pages/Home'
import { loadAdmin, loadModels, loadDashboard, loadDocs, loadLogin, loadPricing, loadTools } from './lib/routes'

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

const Login = lazyPage(() => loadLogin().then(m => m.Login))
const Pricing = lazyPage(() => loadPricing().then(m => m.Pricing))
const DashboardLayout = lazyPage(() => loadDashboard().then(m => m.DashboardLayout))
const Profile = lazyPage(() => loadDashboard().then(m => m.Profile))
const Wallet = lazyPage(() => loadDashboard().then(m => m.Wallet))
const Docs = lazyPage(() => loadDocs().then(m => m.Docs))
const ApiKeys = lazyPage(() => loadTools().then(m => m.ApiKeys))
const TaskLogs = lazyPage(() => loadTools().then(m => m.TaskLogs))
const CreditLogs = lazyPage(() => loadTools().then(m => m.CreditLogs))
const AdminUsers = lazyPage(() => loadAdmin().then(m => m.AdminUsers))
const AdminVendors = lazyPage(() => loadAdmin().then(m => m.AdminVendors))
const AdminEndpoints = lazyPage(() => loadAdmin().then(m => m.AdminEndpoints))
const AdminModels = lazyPage(() => loadModels().then(m => m.AdminModels))
const AdminVendorModels = lazyPage(() => loadAdmin().then(m => m.AdminVendorModels))
const AdminCreditLogs = lazyPage(() => loadAdmin().then(m => m.AdminCreditLogs))
const AdminTaskLogs = lazyPage(() => loadAdmin().then(m => m.AdminTaskLogs))
const AdminApps = lazyPage(() => loadAdmin().then(m => m.AdminApps))
const AdminAppReleases = lazyPage(() => loadAdmin().then(m => m.AdminAppReleases))

function DashboardEntry() {
  return localStorage.getItem('token') ? <DashboardLayout /> : <Navigate to="/login" replace />
}

function ScrollToTop() {
  const { pathname } = useLocation()
  useEffect(() => {
    window.scrollTo(0, 0)
  }, [pathname])
  return null
}

function App() {
  return (
    <>
      <ScrollToTop />
      <Routes>
        <Route path='/' element={<Home />} />
        <Route path='/login' element={<Login />} />
        <Route path='/pricing' element={<Pricing />} />
        <Route path='/docs' element={<Docs />} />
        <Route path='/docs/:slug' element={<Docs />} />

        {/* 控制台 */}
        <Route path='/dashboard' element={<DashboardEntry />}>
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
    </>
  )
}

export default App
