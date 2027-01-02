import '../../sitewide.css'
import { Suspense, useState, useEffect, useMemo, useRef } from 'react'
import { Link, useLocation, Outlet } from 'react-router-dom'
import { User, Coins, PanelLeft, Users, Radio, Key, Box, Link2, Globe, FileText, History, Package, Rocket } from 'lucide-react'
import { cn } from '../../lib/utils'
import { SiteHeader } from '../../components/SiteHeader'
import { SiteBackdrop } from '../../components/SiteBackdrop'
import { SidebarNote } from '../../components/SidebarNote'
import { MobileSectionNav } from '../../components/MobileSectionNav'

export function DashboardLayout() {
  const location = useLocation()
  const [sidebarOpen, setSidebarOpen] = useState(true)
  const outletRef = useRef<HTMLDivElement>(null)

  const isRoot = useMemo(() => {
    try {
      const stored = localStorage.getItem('user')
      if (!stored) return false
      const user = JSON.parse(stored)
      return user.role >= 100
    } catch {
      return false
    }
  }, [])

  const sidebarNav = useMemo(() => {
    const nav = [
      {
        group: '个人',
        items: [
          { title: '个人资料', href: '/dashboard/profile', icon: User },
          { title: '积分', href: '/dashboard/wallet', icon: Coins },
          { title: 'API Keys', href: '/dashboard/api-keys', icon: Key },
          { title: '任务日志', href: '/dashboard/task-logs', icon: FileText },
          { title: '积分日志', href: '/dashboard/credit-logs', icon: History },
        ],
      },
    ]
    if (isRoot) {
      nav.push({
        group: '管理员',
        items: [
          { title: '用户管理', href: '/dashboard/admin/users', icon: Users },
          { title: '端点管理', href: '/dashboard/admin/endpoints', icon: Globe },
          { title: '模型管理', href: '/dashboard/admin/models', icon: Box },
          { title: '供应商管理', href: '/dashboard/admin/vendors', icon: Radio },
          { title: '供应商模型', href: '/dashboard/admin/vendor-models', icon: Link2 },
        ],
      })
      nav.push({
        group: '版本管理',
        items: [
          { title: '应用管理', href: '/dashboard/admin/apps', icon: Package },
          { title: '版本发布', href: '/dashboard/admin/app-releases', icon: Rocket },
        ],
      })
      nav.push({
        group: '运维',
        items: [
          { title: '任务日志', href: '/dashboard/admin/task-logs', icon: FileText },
          { title: '积分日志', href: '/dashboard/admin/credit-logs', icon: History },
        ],
      })
    }
    return nav
  }, [isRoot])

  let seq = 0
  const numberedNav = sidebarNav.map((group) => ({
    ...group,
    items: group.items.map((item) => ({ ...item, index: String(++seq).padStart(2, '0') })),
  }))
  const allItems = numberedNav.flatMap((group) => group.items)
  const currentItem = allItems.find((item) => item.href === location.pathname)

  // 移动端表格卡片用 data-label 显示列名；数据异步渲染后自动补齐。
  useEffect(() => {
    const root = outletRef.current
    if (!root) return
    const labelTables = () => {
      root.querySelectorAll('table').forEach((table) => {
        const headers = Array.from(table.querySelectorAll('thead th')).map((th) => th.textContent?.trim() ?? '')
        table.querySelectorAll<HTMLTableCellElement>('tbody td').forEach((cell) => {
          if (cell.colSpan > 1) return
          const label = headers[cell.cellIndex]
          if (label && cell.dataset.label !== label) cell.dataset.label = label
        })
      })
    }
    const mobile = window.matchMedia('(max-width: 760px)')
    const observer = new MutationObserver(labelTables)
    const sync = () => {
      observer.disconnect()
      if (!mobile.matches) return
      labelTables()
      observer.observe(root, { childList: true, subtree: true })
    }
    sync()
    mobile.addEventListener('change', sync)
    return () => {
      mobile.removeEventListener('change', sync)
      observer.disconnect()
    }
  }, [])

  return (
    <div className='futureai-landing'>
      <div className='page'>
        <SiteHeader />
        <SiteBackdrop />

        <div className={cn('wrap console-layout console-wide', !sidebarOpen && 'console-collapsed')}>
          <aside className='console-side'>
            {sidebarOpen ? (
              <div className='console-side-inner side-panel'>
                <div className='console-side-head side-head'>
                  <div>
                    <div className='eyebrow'><span className='dot'></span><span>Workspace</span></div>
                    <h2>控制台</h2>
                  </div>
                  <button
                    type='button'
                    className='side-collapse'
                    onClick={() => setSidebarOpen(false)}
                    aria-label='收起侧栏'
                    title='收起侧栏'
                  >
                    <PanelLeft className='size-4' />
                  </button>
                </div>

                {numberedNav.map((group) => (
                  <div className='console-group' key={group.group}>
                    <p className='console-group-label'>{group.group}</p>
                    {group.items.map((item) => (
                      <Link
                        key={item.href}
                        to={item.href}
                        className={cn('console-link', location.pathname === item.href && 'active')}
                      >
                        <span className='idx'>{item.index}</span>
                        {item.title}
                      </Link>
                    ))}
                  </div>
                ))}

                <SidebarNote kicker='Guide' title='第一次填 API Key？' to='/docs/api-key' action='查看使用指南'>看使用指南，三步开始创作。</SidebarNote>
              </div>
            ) : (
              <div className='console-side-inner console-side-collapsed'>
                <button
                  type='button'
                  className='side-collapse'
                  onClick={() => setSidebarOpen(true)}
                  aria-label='展开侧栏'
                  title='展开侧栏'
                >
                  <PanelLeft className='size-4' />
                </button>
                <nav className='console-rail' aria-label='控制台导航'>
                  {allItems.map((item) => (
                    <Link
                      key={item.href}
                      to={item.href}
                      title={item.title}
                      className={cn('console-rail-link', location.pathname === item.href && 'active')}
                    >
                      {item.index}
                    </Link>
                  ))}
                </nav>
              </div>
            )}
          </aside>

          <main className='console-main'>
            <MobileSectionNav
              id='console-mobile-menu'
              eyebrow='控制台 · 当前页面'
              currentTitle={currentItem?.title ?? '菜单'}
              groups={numberedNav.map(({ group, items }) => ({ title: group, items }))}
              ariaLabel='控制台导航'
            />
            <div className='console-outlet' ref={outletRef}>
              <Suspense fallback={<div role="status" className="p-8">正在加载页面…</div>}>
                <Outlet />
              </Suspense>
            </div>
          </main>
        </div>
      </div>
    </div>
  )
}
