import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'

type SidebarNoteProps = {
  kicker: string
  title: string
  children: ReactNode
  to: string
  action: string
}

/** The one shared note card at the bottom of every desktop sidebar. */
export function SidebarNote({ kicker, title, children, to, action }: SidebarNoteProps) {
  return (
    <div className='side-note'>
      <div className='eyebrow'><span className='dot'></span><span>{kicker}</span></div>
      <strong>{title}</strong>
      <p>{children}</p>
      <Link to={to}>{action} <span>↗</span></Link>
    </div>
  )
}
