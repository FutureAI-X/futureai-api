declare global {
  interface Window {
    preparePage?: (path: string, token: string | null) => void
    takePageRequest?: (url: string, token: string | null) => Promise<Response> | undefined
  }
}

// 开发服务器、非首屏请求和登录状态变化时直接使用普通 fetch。
export function pageRequest(url: string, token: string | null = null) {
  return window.takePageRequest?.(url, token)
    ?? fetch(url, { headers: token ? { Authorization: 'Bearer ' + token } : {} })
}
