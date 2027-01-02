import { useEffect, useRef, useState } from 'react'
import { Link, useLocation } from 'react-router-dom'
import { PanelLeft } from 'lucide-react'
import { cn } from '../lib/utils'

export interface MobileSectionNavItem {
  title: string
  href: string
  index: string
}

export interface MobileSectionNavGroup {
  title: string
  items: MobileSectionNavItem[]
}

interface MobileSectionNavProps {
  id: string
  eyebrow: string
  currentTitle: string
  groups: MobileSectionNavGroup[]
  ariaLabel: string
}

/** 文档 / 控制台共用的移动端二级菜单：当前页面 + 可展开的全部分组入口。 */
export function MobileSectionNav({ id, eyebrow, currentTitle, groups, ariaLabel }: MobileSectionNavProps) {
  const location = useLocation()
  const [open, setOpen] = useState(false)
  const buttonRef = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    setOpen(false)
  }, [location.pathname])

  useEffect(() => {
    if (!open) return
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setOpen(false)
        buttonRef.current?.focus()
      }
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [open])

  return (
    <div className='console-mobile-nav'>
      <button
        ref={buttonRef}
        type='button'
        className='console-mobile-toggle'
        aria-expanded={open}
        aria-controls={id}
        onClick={() => setOpen((value) => !value)}
      >
        <span className='console-mobile-current'><small>{eyebrow}</small><strong>{currentTitle}</strong></span>
        <span className='console-mobile-action'><PanelLeft aria-hidden='true' />{open ? '收起菜单' : '全部菜单'}</span>
      </button>
      {open && (
        <nav className='console-mobile-menu' id={id} aria-label={ariaLabel}>
          {groups.map((group) => (
            <div className='console-group' key={group.title}>
              <p className='console-group-label'>{group.title}</p>
              {group.items.map((item) => {
                const active = location.pathname === item.href
                return (
                  <Link
                    key={item.href}
                    to={item.href}
                    className={cn('console-link', active && 'active')}
                    aria-current={active ? 'page' : undefined}
                    onClick={() => setOpen(false)}
                  >
                    <span className='idx'>{item.index}</span>
                    {item.title}
                  </Link>
                )
              })}
            </div>
          ))}
        </nav>
      )}
    </div>
  )
}
