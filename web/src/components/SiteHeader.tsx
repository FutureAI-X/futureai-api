import { useEffect, useRef, useState } from 'react'
import { Link, useLocation } from 'react-router-dom'
import { HomeAccountMenu } from './HomeAccountMenu'
import './SiteHeader.css'

export type SiteUser = { username: string; display_name?: string; role?: string }

export function readStoredUser(): SiteUser | null {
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

const NAV_ITEMS = [
  { label: '主页', href: '/' },
  { label: '控制台', href: '/dashboard/profile' },
  { label: '模型广场', href: '/pricing' },
  { label: '文档', href: '/docs' },
]

function isNavItemActive(pathname: string, href: string) {
  if (href === '/') return pathname === '/'
  if (href === '/dashboard/profile') return pathname === '/dashboard' || pathname.startsWith('/dashboard/')
  return pathname === href || pathname.startsWith(href + '/')
}

export function SiteHeader() {
  const location = useLocation()
  const [menuOpen, setMenuOpen] = useState(false)
  const [scrolled, setScrolled] = useState(false)
  const [user] = useState<SiteUser | null>(readStoredUser)
  const headerRef = useRef<HTMLElement>(null)
  const menuButtonRef = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    if (!menuOpen) return
    const onPointerDown = (event: PointerEvent) => {
      if (headerRef.current && !headerRef.current.contains(event.target as Node)) setMenuOpen(false)
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setMenuOpen(false)
        menuButtonRef.current?.focus()
      }
    }
    document.addEventListener('pointerdown', onPointerDown)
    document.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('pointerdown', onPointerDown)
      document.removeEventListener('keydown', onKeyDown)
    }
  }, [menuOpen])

  useEffect(() => {
    const onResize = () => { if (window.innerWidth > 760) setMenuOpen(false) }
    window.addEventListener('resize', onResize)
    return () => window.removeEventListener('resize', onResize)
  }, [])

  useEffect(() => {
    const onScroll = () => setScrolled(window.scrollY > 20)
    onScroll()
    window.addEventListener('scroll', onScroll, { passive: true })
    return () => window.removeEventListener('scroll', onScroll)
  }, [])

  const navLinkClass = (href: string) => (isNavItemActive(location.pathname, href) ? 'active' : undefined)

  return (
    <header className='home-header' ref={headerRef}>
      <div className={`site-wrap topbar${scrolled ? ' is-scrolled' : ''}`}>
        <Link className='brand' to='/'>
          <img className='brand-logo' src='/home/logo-mark-front.png' alt='' width='40' height='40' />
          <span>FutureAI API</span>
        </Link>
        <nav className='main-nav' aria-label='主导航'>
          {NAV_ITEMS.map((item) => (
            <Link key={item.href} className={navLinkClass(item.href)} aria-current={isNavItemActive(location.pathname, item.href) ? 'page' : undefined} to={item.href}>
              {item.label}
            </Link>
          ))}
        </nav>
        <div className='nav-actions'>
          {user ? <HomeAccountMenu user={user} /> : <Link className='nav-login' to='/login'>登录 <span>→</span></Link>}
          <button
            ref={menuButtonRef}
            className='menu-btn'
            type='button'
            aria-label={menuOpen ? '关闭导航菜单' : '打开导航菜单'}
            aria-expanded={menuOpen}
            aria-controls='mobile-menu'
            onClick={() => setMenuOpen((open) => !open)}
          >
            <span className='menu-bars' aria-hidden='true'><i></i><i></i></span>
          </button>
        </div>
        <nav
          className='mobile-menu'
          id='mobile-menu'
          aria-label='移动端导航'
          hidden={!menuOpen}
          onClick={() => setMenuOpen(false)}
        >
          {NAV_ITEMS.map((item) => (
            <Link key={item.href} className={navLinkClass(item.href)} aria-current={isNavItemActive(location.pathname, item.href) ? 'page' : undefined} to={item.href}>
              {item.label}
            </Link>
          ))}
        </nav>
      </div>
    </header>
  )
}
