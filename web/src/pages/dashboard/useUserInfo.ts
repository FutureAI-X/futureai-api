import { pageRequest } from '../../lib/page-request'
import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'

interface UserInfo {
  id: number
  username: string
  display_name?: string
  role: number
  status: number
  email?: string
  credits: number
  used_credits: number
}

// 仅合并同一令牌下尚未完成的请求，不缓存余额。
async function fetchInfo(token: string) {
  const response = await pageRequest('/api/user/info', token)
  if (response.status === 401) return { unauthorized: true } as const
  const result: { success: boolean; data?: UserInfo } = await response.json()
  return { unauthorized: false, user: result.success ? result.data : null } as const
}

let pending: { token: string; request: ReturnType<typeof fetchInfo> } | undefined

function getInfo(token: string) {
  if (pending?.token === token) return pending.request
  const request = fetchInfo(token).finally(() => {
    if (pending?.request === request) pending = undefined
  })
  pending = { token, request }
  return request
}

export function useUserInfo() {
  const navigate = useNavigate()
  const [user, setUser] = useState<UserInfo | null>(null)
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    const token = localStorage.getItem('token')
    if (!token) return // DashboardLayout 处理未登录跳转
    let active = true
    getInfo(token)
      .then((result) => {
        if (!active || token !== localStorage.getItem('token')) return
        if (result.unauthorized) {
          localStorage.removeItem('token')
          localStorage.removeItem('user')
          navigate('/login')
        } else if (result.user) {
          setUser(result.user)
        }
      })
      .catch(() => {})
      .finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [navigate])

  return { user, setUser, loading }
}
