export const loadLogin = () => import('../pages/Login')
export const loadPricing = () => import('../pages/Pricing')
export const loadDocs = () => import('../pages/Docs')
export const loadDashboard = () => import('../pages/dashboard/overview')
export const loadTools = () => import('../pages/dashboard/routes')
export const loadModels = () => import('../pages/admin/Models')
export const loadAdmin = () => import('../pages/admin/routes')

// 只预取代码，不在悬停时读取用户数据。
export function installNavigationHints() {
  document.addEventListener('click', event => {
    if (event.button !== 0 || event.ctrlKey || event.metaKey || event.altKey || event.shiftKey) return
    const link = event.target instanceof Element && event.target.closest('a')
    if (!link || !link.getAttribute('href')?.startsWith('#/') || link.target || link.hash === location.hash) return
    // 资料与积分页共用 useUserInfo 的在途请求。
    const info = /^#\/dashboard\/(profile|wallet)$/
    if (info.test(location.hash) && info.test(link.hash)) return
    window.preparePage?.(link.hash.slice(1), localStorage.getItem('token'))
  }, true)

  const connection = (navigator as Navigator & { connection?: { saveData?: boolean; effectiveType?: string } }).connection
  if (connection?.saveData || connection?.effectiveType?.includes('2g')) return

  function warm(event: Event) {
    if (!(event.target instanceof Element)) return
    if (location.hash === '#/login' && event.target instanceof HTMLInputElement) {
      void loadDashboard().catch(() => {})
      return
    }
    const path = event.target.closest('a')?.hash.slice(1)
    if (!path || path === location.hash.slice(1)) return
    const load = path === '/login' || (path.startsWith('/dashboard') && !localStorage.getItem('token')) ? loadLogin
      : path === '/pricing' ? loadPricing
      : path.startsWith('/docs') ? loadDocs
      : path === '/dashboard/admin/models' ? loadModels
      : path.startsWith('/dashboard/admin/') ? loadAdmin
      : /^\/dashboard\/(api-keys|task-logs|credit-logs)$/.test(path) ? loadTools
      : path.startsWith('/dashboard') ? loadDashboard : null
    if (load) void load().catch(() => {})
  }
  // 鼠标扫过导航时不抢占当前页面带宽，按下或键盘聚焦仍立即加载。
  let hoverTimer: number | undefined
  document.addEventListener('pointerover', event => {
    if (event.pointerType !== 'mouse' || !(event.target instanceof Element)) return
    if (event.target.closest('a')) hoverTimer = window.setTimeout(() => warm(event), 90)
  })
  document.addEventListener('pointerout', () => window.clearTimeout(hoverTimer))
  document.addEventListener('pointerdown', () => window.clearTimeout(hoverTimer))
  document.addEventListener('pointerdown', warm)
  document.addEventListener('focusin', warm)
}
