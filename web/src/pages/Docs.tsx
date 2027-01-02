import '../sitewide.css'
import brand from '../assets/brand.webp'
import { Link, Navigate, useParams } from 'react-router-dom'
import { SiteHeader } from '../components/SiteHeader'
import { SiteBackdrop } from '../components/SiteBackdrop'
import { SidebarNote } from '../components/SidebarNote'
import { MobileSectionNav } from '../components/MobileSectionNav'
import { DOC_GROUPS, DOCS } from '../docs/content'

const DOC_NAV_GROUPS = DOC_GROUPS.map((group) => ({
  title: group.title,
  items: group.items.map((entry) => ({
    title: entry.title,
    href: `/docs/${entry.slug}`,
    index: String(DOCS.findIndex((doc) => doc.slug === entry.slug) + 1).padStart(2, '0'),
  })),
}))

export function Docs() {
  const { slug } = useParams<{ slug: string }>()
  const index = slug ? DOCS.findIndex((doc) => doc.slug === slug) : 0
  if (slug && index === -1) return <Navigate to='/docs' replace />

  const doc = DOCS[index]
  const currentGroup = DOC_GROUPS.find((group) => group.items.some((item) => item.slug === doc.slug))?.title || '文档中心'
  const prev = index > 0 ? DOCS[index - 1] : null
  const next = index < DOCS.length - 1 ? DOCS[index + 1] : null

  return (
    <div className='futureai-landing'>
      <div className='page'>
        <SiteHeader />
        <SiteBackdrop />

        <main className='docs-page'>
          <div className='wrap docs-layout'>
            <aside className='docs-side'>
              <div className='docs-side-inner side-panel'>
                <div className='side-head'>
                  <div>
                    <div className='eyebrow'><span className='dot'></span><span>Documentation</span></div>
                    <h2>文档中心</h2>
                  </div>
                </div>
                {DOC_GROUPS.map((group) => (
                  <div className='docs-group' key={group.title}>
                    <h3>{group.title}</h3>
                    {group.items.map((entry) => {
                      const active = entry.slug === doc.slug
                      return (
                        <Link
                          key={entry.slug}
                          to={`/docs/${entry.slug}`}
                          className={`docs-link${active ? ' active' : ''}`}
                          aria-current={active ? 'page' : undefined}
                        >
                          {entry.title}
                        </Link>
                      )
                    })}
                  </div>
                ))}
                <SidebarNote kicker='Help' title='没找到需要的说明？' to='/docs/contact' action='联系我们'>通过联系方式找到我们。</SidebarNote>
              </div>
            </aside>

            <article className='docs-main'>
              <MobileSectionNav
                id='docs-mobile-menu'
                eyebrow='文档中心 · 当前页面'
                currentTitle={doc.title}
                groups={DOC_NAV_GROUPS}
                ariaLabel='文档目录'
              />

              <header className='docs-head'>
                <div className='eyebrow'><span className='dot'></span><span>Documentation</span><span className='slash'>/</span><span>使用指南</span></div>
                <div className='docs-breadcrumb'>
                  文档中心<span className='sep'>/</span>{currentGroup}<span className='sep'>/</span>{doc.title}
                </div>
                <h1 className='docs-title'>{doc.title}</h1>
                <p className='docs-summary'>{doc.summary}</p>
              </header>

              <div className='docs-article'>{doc.content}</div>

              {(prev || next) && (
                <nav className='docs-pager' aria-label='文档分页'>
                  {prev ? (
                    <Link className='docs-next docs-prev' to={`/docs/${prev.slug}`}>
                      <small>上一篇 · PREV</small>
                      <strong>{prev.title}</strong>
                    </Link>
                  ) : <span />}
                  {next ? (
                    <Link className='docs-next' to={`/docs/${next.slug}`}>
                      <small>下一篇 · NEXT</small>
                      <strong>{next.title}</strong>
                    </Link>
                  ) : null}
                </nav>
              )}
            </article>
          </div>
        </main>

        <footer className='footer'>
          <div className='wrap'>
            <div className='footer-top'>
              <div className='footer-brand'>
                <Link className='brand' to='/'><img className='brand-logo' src={brand} alt='' width='40' height='40' /><span>FutureAI API</span></Link>
                <p className='copyline'>FutureAI 桌面应用，一套完整的 AI 创作体验。</p>
              </div>
              <div className='footer-links'><Link to='/pricing'>模型广场</Link><Link to='/docs'>使用指南</Link><Link to='/docs/image'>FutureAI Image</Link><Link to='/docs/video'>FutureAI Video</Link><Link to='/docs/audio'>FutureAI Audio</Link><Link to='/docs/contact'>联系我们</Link></div>
            </div>
            <div className='footer-bottom'><span>© 2026 FutureAI API · futureaiapi.com</span><span>为下一次创作而生</span></div>
          </div>
        </footer>
      </div>
    </div>
  )
}
