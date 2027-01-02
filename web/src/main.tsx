import { createRoot, hydrateRoot } from 'react-dom/client'
import { HashRouter } from 'react-router-dom'
import './index.css'
import App from './App'
import { installNavigationHints } from './lib/routes'

const root = document.getElementById('root')!
const app = <HashRouter><App /></HashRouter>
if (root.hasChildNodes() && (!location.hash || location.hash === '#/')) {
  hydrateRoot(root, app)
} else {
  // 首次直达分包时保留占位，React 准备好页面后直接提交，避免先提交一次 Suspense。
  const loading = document.createElement('div')
  loading.className = 'p-8 text-center'
  loading.role = 'status'
  loading.textContent = '正在加载页面…'
  root.replaceChildren(loading)
  createRoot(root).render(app)
}
installNavigationHints()
