import { useEffect, useRef, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { ChevronDown, LogOut, User } from 'lucide-react'
import { getUserAvatarFallback } from '../lib/avatar'

type HomeAccountUser = { username: string; display_name?: string; role?: string }

const roleLabels: Record<string, string> = {
  admin: '管理员',
  user: '普通用户',
  root: '超级管理员',
}

export function HomeAccountMenu({ user }: { user: HomeAccountUser }) {
  const navigate = useNavigate()
  const [open, setOpen] = useState(false)
  const rootRef = useRef<HTMLDivElement>(null)
  const buttonRef = useRef<HTMLButtonElement>(null)

  const displayName = user.display_name || user.username
  const roleLabel = roleLabels[user.role || ''] || '用户'
  const avatarFallback = getUserAvatarFallback(user.username || displayName)

  useEffect(() => {
    if (!open) return
    const onPointerDown = (event: PointerEvent) => {
      if (rootRef.current && !rootRef.current.contains(event.target as Node)) setOpen(false)
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setOpen(false)
        buttonRef.current?.focus()
      }
    }
    document.addEventListener('pointerdown', onPointerDown)
    document.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('pointerdown', onPointerDown)
      document.removeEventListener('keydown', onKeyDown)
    }
  }, [open])

  const handleLogout = () => {
    setOpen(false)
    localStorage.removeItem('token')
    localStorage.removeItem('data_key')
    localStorage.removeItem('user')
    navigate('/login')
  }

  return (
    <div className='home-account' ref={rootRef}>
      <button
        ref={buttonRef}
        type='button'
        className='home-account-trigger'
        aria-label={`账户菜单：${displayName}`}
        aria-haspopup='menu'
        aria-expanded={open}
        aria-controls='home-account-menu'
        onClick={() => setOpen((value) => !value)}
      >
        <span className='home-account-avatar' aria-hidden='true'>{avatarFallback}</span>
        <span className='home-account-name'>{displayName}</span>
        <ChevronDown className='home-account-chevron' aria-hidden='true' />
      </button>

      {open && (
        <div className='home-account-menu' id='home-account-menu' role='menu' aria-label='账户菜单'>
          <div className='home-account-summary'>
            <span className='home-account-avatar home-account-avatar-lg' aria-hidden='true'>{avatarFallback}</span>
            <div className='home-account-meta'>
              <strong>{displayName}</strong>
              <span>{roleLabel}{user.username && user.username !== displayName ? ` · @${user.username}` : ''}</span>
            </div>
          </div>
          <Link to='/dashboard/profile' role='menuitem' className='home-account-item' onClick={() => setOpen(false)}>
            <User aria-hidden='true' />
            个人中心
          </Link>
          <button type='button' role='menuitem' className='home-account-item home-account-logout' onClick={handleLogout}>
            <LogOut aria-hidden='true' />
            退出登录
          </button>
        </div>
      )}
    </div>
  )
}
