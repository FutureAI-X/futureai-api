import { useEffect, useState } from 'react'
import { pageRequest } from './page-request'

type LogEndpoint = `/api/${'admin' | 'user'}/${'task' | 'credit'}-logs`

// 切换分页或筛选时撤销旧请求，防止慢响应覆盖当前页。已完成的日志不做跨页缓存。
export function useLogPage<T>(endpoint: LogEndpoint, page: number, pageSize: number, status = '', userID = 0) {
  const query = new URLSearchParams({ page: String(page), page_size: String(pageSize) })
  if (status) query.set('status', status)
  if (userID) query.set('user_id', String(userID))
  const url = endpoint + '?' + query
  const [result, setResult] = useState<{ url: string; items: T[]; total: number; failed: boolean }>()
  useEffect(() => {
    const controller = new AbortController()
    const token = localStorage.getItem('token')
    const active = () => !controller.signal.aborted && token === localStorage.getItem('token')
    pageRequest(url, token, controller.signal)
      .then(response => response.json())
      .then(res => {
        if (!active()) return
        if (!res.success) throw new Error('获取日志失败')
        setResult({ url, items: res.data.items ?? [], total: res.data.total, failed: false })
      })
      .catch(() => {
        if (active()) setResult({ url, items: [], total: 0, failed: true })
      })
    return () => controller.abort()
  }, [url])
  return {
    loading: result?.url !== url,
    items: result?.items ?? [],
    total: result?.total ?? 0,
    failed: result?.failed,
  }
}
