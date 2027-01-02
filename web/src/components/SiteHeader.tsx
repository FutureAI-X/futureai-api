import brand from '../assets/brand.webp'
import { useEffect, useRef, useState } from 'react'
import { Link, useLocation } from 'react-router-dom'
import { ArrowUpRight, AudioLines, Image as ImageIcon, Video } from 'lucide-react'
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

const CLIENT_LINKS = [
  { label: 'FutureAI Image', description: '图像生成', href: '/docs/image', tone: 'image', icon: ImageIcon },
  { label: 'FutureAI Video', description: '视频生成', href: '/docs/video', tone: 'video', icon: Video },
  { label: 'FutureAI Audio', description: '语音合成', href: '/docs/audio', tone: 'audio', icon: AudioLines },
]

function isNavItemActive(pathname: string, href: string) {
  if (href === '/') return pathname === '/'
  if (href === '/dashboard/profile') return pathname === '/dashboard' || pathname.startsWith('/dashboard/')
  return pathname === href || pathname.startsWith(href + '/')
}

export function SiteHeader() {
  const location = useLocation()
  const [menuOpen, setMenuOpen] = useState(false)
  const [clientsOpen, setClientsOpen] = useState(false)
  const [mobileClientsOpen, setMobileClientsOpen] = useState(false)
  const [scrolled, setScrolled] = useState(false)
  const [user] = useState<SiteUser | null>(readStoredUser)
  const headerRef = useRef<HTMLElement>(null)
  const menuButtonRef = useRef<HTMLButtonElement>(null)
  const clientsRef = useRef<HTMLDivElement>(null)
  const clientsButtonRef = useRef<HTMLButtonElement>(null)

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
    if (!clientsOpen) return
    const onPointerDown = (event: PointerEvent) => {
      if (clientsRef.current && !clientsRef.current.contains(event.target as Node)) setClientsOpen(false)
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setClientsOpen(false)
        clientsButtonRef.current?.focus()
      }
    }
    document.addEventListener('pointerdown', onPointerDown)
    document.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('pointerdown', onPointerDown)
      document.removeEventListener('keydown', onKeyDown)
    }
  }, [clientsOpen])

  useEffect(() => {
    setClientsOpen(false)
    setMobileClientsOpen(false)
    setMenuOpen(false)
  }, [location.pathname])

  useEffect(() => {
    if (!menuOpen) setMobileClientsOpen(false)
  }, [menuOpen])

  useEffect(() => {
    const onResize = () => {
      if (window.innerWidth > 760) {
        setMenuOpen(false)
        setClientsOpen(false)
        setMobileClientsOpen(false)
      }
    }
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
          <img className='brand-logo' src={brand} alt='' width='40' height='40' />
          <span>FutureAI API</span>
        </Link>
        <nav className='main-nav' aria-label='主导航'>
          {NAV_ITEMS.slice(0, 3).map((item) => (
            <Link key={item.href} className={navLinkClass(item.href)} aria-current={isNavItemActive(location.pathname, item.href) ? 'page' : undefined} to={item.href}>
              {item.label}
            </Link>
          ))}
          <div className='nav-clients' ref={clientsRef}>
            <button
              ref={clientsButtonRef}
              type='button'
              className='nav-clients-trigger'
              aria-expanded={clientsOpen}
              aria-controls='clients-menu'
              onClick={() => setClientsOpen((open) => !open)}
            >
              客户端
            </button>
            {clientsOpen && (
              <div className='nav-clients-menu' id='clients-menu' aria-label='客户端应用'>
                <div className='nav-clients-kicker'>桌面客户端 <span>CLIENTS</span></div>
                {CLIENT_LINKS.map((item) => {
                  const Icon = item.icon
                  const current = location.pathname === item.href
                  return (
                    <Link
                      key={item.href}
                      className={`nav-client-item${current ? ' current' : ''}`}
                      aria-current={current ? 'page' : undefined}
                      to={item.href}
                      onClick={() => setClientsOpen(false)}
                    >
                      <span className={`nav-client-icon ${item.tone}`}><Icon aria-hidden='true' /></span>
                      <span className='nav-client-copy'><b>{item.label}</b><small>{item.description}</small></span>
                      <ArrowUpRight className='nav-client-arrow' aria-hidden='true' />
                    </Link>
                  )
                })}
              </div>
            )}
          </div>
          {NAV_ITEMS.slice(3).map((item) => (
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
        >
          {NAV_ITEMS.slice(0, 3).map((item) => (
            <Link key={item.href} className={navLinkClass(item.href)} aria-current={isNavItemActive(location.pathname, item.href) ? 'page' : undefined} to={item.href} onClick={() => setMenuOpen(false)}>
              {item.label}
            </Link>
          ))}
          <div className='mobile-clients'>
            <button
              type='button'
              className='mobile-clients-trigger'
              aria-expanded={mobileClientsOpen}
              aria-controls='mobile-clients-menu'
              onClick={() => setMobileClientsOpen((open) => !open)}
            >
              <span>客户端</span>
            </button>
            {mobileClientsOpen && (
              <div className='mobile-clients-list' id='mobile-clients-menu'>
                {CLIENT_LINKS.map((item) => {
                  const Icon = item.icon
                  const current = location.pathname === item.href
                  return (
                    <Link
                      key={item.href}
                      className={`mobile-client-link${current ? ' current' : ''}`}
                      aria-current={current ? 'page' : undefined}
                      to={item.href}
                      onClick={() => { setMobileClientsOpen(false); setMenuOpen(false) }}
                    >
                      <span className={`nav-client-icon ${item.tone}`}><Icon aria-hidden='true' /></span>
                      <span>{item.label}</span>
                    </Link>
                  )
                })}
              </div>
            )}
          </div>
          {NAV_ITEMS.slice(3).map((item) => (
            <Link key={item.href} className={navLinkClass(item.href)} aria-current={isNavItemActive(location.pathname, item.href) ? 'page' : undefined} to={item.href} onClick={() => setMenuOpen(false)}>
              {item.label}
            </Link>
          ))}
        </nav>
      </div>
    </header>
  )
}
