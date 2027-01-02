// 由 finish-build 内联到 head。在 React 下载前只请求当前地址需要的资源。
// 此函数运行在浏览器中，不能引用本模块的其它变量。
export function bootstrap(files) {
  const path = location.hash.slice(1).split('?')[0] || '/'
  const hinted = new Set()
  function hint(href, rel, as) {
    if (hinted.has(href)) return
    hinted.add(href)
    const link = document.createElement('link')
    link.rel = rel
    if (as !== 'image' && rel !== 'preconnect') link.crossOrigin = 'anonymous'
    if (as) link.as = as
    if (as === 'image') link.fetchPriority = 'high'
    link.href = href
    document.head.append(link)
  }

  if (path === '/') {
    for (const url of files.images) hint(url, 'preload', 'image')
    // template 内的图片在其它路由不会发起下载。解析结束即可展示，不等待模块。
    document.addEventListener('readystatechange', () => {
      if (!location.hash || location.hash === '#/') {
        document.getElementById('root').append(document.getElementById('home').content)
      }
    }, { once: true })
  }

  let token
  try { token = localStorage.getItem('token') } catch { /* 禁用存储时只加载公开页面 */ }
  const pages = []
  if (path === '/pricing') pages.push('pricing')
  if (path === '/login') pages.push('login')
  if (path.startsWith('/docs')) {
    pages.push('docs')
  }
  if (path.startsWith('/dashboard')) {
    if (!token) pages.push('login')
    else {
      pages.push('overview')
      if (path === '/dashboard/admin/models') pages.push('models')
      else if (path.startsWith('/dashboard/admin/')) pages.push('admin')
      if (/^\/dashboard\/(api-keys|task-logs|credit-logs)$/.test(path)) pages.push('tools')
    }
  }
  for (const url of new Set(pages.flatMap(page => files[page]))) {
    if (url.endsWith('.css')) hint(url, 'preload', 'style')
    else hint(url, 'modulepreload')
  }

  // 只在真正导航时预取数据。一次性移交给页面，避免缓存余额或密钥。
  const urls = {
    '/pricing': '/api/pricing',
    '/dashboard/admin/task-logs': '/api/admin/task-logs?page=1&page_size=20',
    '/dashboard/admin/credit-logs': '/api/admin/credit-logs?page=1&page_size=20',
    '/dashboard/profile': '/api/user/info',
    '/dashboard/wallet': '/api/user/info',
    '/dashboard/api-keys': '/api/user/tokens',
    '/dashboard/task-logs': '/api/user/task-logs?page=1&page_size=20',
    '/dashboard/credit-logs': '/api/user/credit-logs?page=1&page_size=20',
  }
  let pending
  window.preparePage = (next, auth) => {
    const image = files.docsImages[next]
    if (image) hint(image, 'preload', 'image')
    else if (next === '/docs/contact' && files.contactOrigin) hint(files.contactOrigin, 'preconnect')
    const url = urls[next]
    if (!Object.hasOwn(urls, next) || (!auth && next !== '/pricing')) {
      pending = undefined
      return
    }
    const key = next === '/pricing' ? null : auth
    if (pending?.url === url && pending.key === key) return
    pending?.controller.abort()
    const controller = new AbortController()
    const request = fetch(url, { signal: controller.signal, headers: key ? { Authorization: 'Bearer ' + key } : {} })
    const entry = { url, key, request, controller }
    pending = entry
    request.catch(() => { if (pending === entry) pending = undefined })
    setTimeout(() => { if (pending === entry) pending = undefined }, 15000)
  }
  window.takePageRequest = (url, key, signal) => {
    if (!pending || pending.url !== url || pending.key !== key) return
    const { request, controller } = pending
    signal?.addEventListener('abort', () => controller.abort(), { once: true })
    pending = undefined
    return request
  }
  window.preparePage(path, token)
}
