import { useState, useSyncExternalStore } from 'react'

type SiteUser = { username: string; display_name?: string; role?: string }

function readStoredUser(): SiteUser | null {
  const token = localStorage.getItem('token')
  const raw = localStorage.getItem('user')
  if (!token || !raw) return null
  try {
    return JSON.parse(raw) as SiteUser
  } catch {
    localStorage.removeItem('token')
    localStorage.removeItem('data_key')
    localStorage.removeItem('user')
    return null
  }
}

// 预渲染不含账号信息。首次水合时与静态内容一致，随后使用本机登录状态。
const subscribe = () => () => {}
export function useHydrated() {
  return useSyncExternalStore(subscribe, () => true, () => false)
}

export function useSiteUser() {
  const hydrated = useHydrated()
  const [user] = useState(() => typeof window === 'undefined' ? null : readStoredUser())
  return hydrated ? user : null
}
