import { useEffect, useRef, useState, type AnchorHTMLAttributes } from 'react'
import { Link } from 'react-router-dom'
import { HomeAccountMenu } from '../components/HomeAccountMenu'
import './Home.css'

type StoredUser = { username: string; display_name?: string; role?: string }

/** Internal links stay inside the HashRouter shell; external/hash links stay native. */
function A({ href, ...props }: AnchorHTMLAttributes<HTMLAnchorElement> & { href: string }) {
  if (href.startsWith('/')) return <Link to={href} {...props} />
  return <a href={href} {...props} />
}

function readStoredUser(): StoredUser | null {
  const token = localStorage.getItem('token')
  const raw = localStorage.getItem('user')
  if (!token || !raw) return null
  try {
    return JSON.parse(raw) as StoredUser
  } catch {
    localStorage.removeItem('token')
    localStorage.removeItem('data_key')
    localStorage.removeItem('user')
    return null
  }
}

type HomeHeaderProps = { user: StoredUser | null; loginHref: string }

function HomeHeader({ user, loginHref }: HomeHeaderProps) {
  const [menuOpen, setMenuOpen] = useState(false)
  const [scrolled, setScrolled] = useState(false)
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

  return (
    <header className='home-header' ref={headerRef}>
      <div className={`wrap topbar${scrolled ? ' is-scrolled' : ''}`}>
      <A className='brand' href='/'>
        <img className='brand-logo' src='/home/logo-mark-front.png' alt='' width='40' height='40' />
        <span>FutureAI API</span>
      </A>
      <nav className='main-nav' aria-label='主导航'>
        <A className='active' href='/' aria-current='page'>主页</A>
        <A href='/dashboard/profile'>控制台</A>
        <A href='/pricing'>模型广场</A>
        <A href='/docs'>文档</A>
      </nav>
      <div className='nav-actions'>
        {user ? (
          <HomeAccountMenu user={user} />
        ) : (
          <A className='nav-login' href={loginHref}>登录 <span>→</span></A>
        )}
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
        <A className='active' href='/' aria-current='page'>主页</A>
        <A href='/dashboard/profile'>控制台</A>
        <A href='/pricing'>模型广场</A>
        <A href='/docs'>文档</A>
      </nav>
      </div>
    </header>
  )
}

export function Home() {
  const [user] = useState<StoredUser | null>(readStoredUser)
  const loginHref = user ? '/dashboard/profile' : '/login'

  return (
    <div className='futureai-landing'>
      <div className='page'>
        <HomeHeader user={user} loginHref={loginHref} />

<main>
    <section className="hero">
      <div className="hero-grid-bg"></div><div className="hero-glow-lime"></div><div className="hero-glow-blue"></div>
      <div className="wrap hero-layout">
        <div className="hero-copy">
          <div className="eyebrow"><span className="dot"></span><span>AI 创作桌面套件</span><span className="slash">/</span><span>Creative Desktop Suite</span></div>
          <h1><span className="heavy"><em>一个账号，</em></span>把想象做成作品。</h1>
          <p className="hero-lead">三款桌面应用，把图像、视频和声音装进一张桌面。<br />用同一个账号开始，把灵感做成作品。</p>
          <div className="actions">
            <A className="btn btn-dark" href={loginHref}>登录控制台 <svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round"><path d="M4 10h12M11 5l5 5-5 5"/></svg></A>
            <A className="btn btn-outline" href="/pricing">浏览模型广场 <svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round"><path d="M6 14 14 6M8 6h6v6"/></svg></A>
          </div>
          <ul className="proof">
            <li><span className="check"><svg viewBox="0 0 12 12" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round"><path d="m2.5 6.2 2.1 2.1 4.9-4.9"/></svg></span>一个账号通用</li>
            <li><span className="check"><svg viewBox="0 0 12 12" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round"><path d="m2.5 6.2 2.1 2.1 4.9-4.9"/></svg></span>积分按需使用</li>
            <li><span className="check"><svg viewBox="0 0 12 12" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round"><path d="m2.5 6.2 2.1 2.1 4.9-4.9"/></svg></span>失败自动退积分</li>
          </ul>
          <p className="account-line">还没有账号？<A href="/docs/consulting">了解咨询服务 <span>↗</span></A></p>
        </div>

        <div className="portal-stage" aria-label="三种模态入口">
          <div className="portal-grid">
            <A className="portal portal-image" href="/docs/image">
              <img src="/home/sample-lake2.jpg" alt="图像生成样张示意" />
              <div className="portal-top"><span className="portal-no">01</span></div>
              <div className="portal-body"><span className="portal-en">FutureAI Image</span><h3>图像<br />生成</h3><span className="portal-model">seedream-5-5</span><span className="portal-arrow"><svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round"><path d="M6 14 14 6M8 6h6v6"/></svg></span></div>
            </A>
            <A className="portal portal-video" href="/docs/video">
              <img src="/home/sample-night.jpg" alt="视频生成样张示意" />
              <div className="portal-top"><span className="portal-no">02</span></div>
              <div className="portal-body"><span className="portal-en">FutureAI Video</span><h3>视频<br />生成</h3><span className="portal-model">MiniMax-H3</span><span className="portal-arrow"><svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round"><path d="M6 14 14 6M8 6h6v6"/></svg></span></div>
            </A>
            <A className="portal portal-voice" href="/docs/audio">
              <div className="portal-waves" aria-hidden="true"><i></i><i></i><i></i><i></i><i></i></div>
              <div className="portal-top"><span className="portal-no">03</span></div>
              <div className="portal-body"><span className="portal-en">FutureAI Audio</span><h3>语音<br />合成</h3><span className="portal-model">DeepSeek-TTS</span><span className="portal-arrow"><svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round"><path d="M6 14 14 6M8 6h6v6"/></svg></span></div>
            </A>
          </div>
          <div className="portal-caption"><span><b>三种模态</b> · 一个账号</span><span>概念样张 · 画面示意</span></div>
        </div>
      </div>
    </section>

    <section className="logos-strip" aria-label="模型厂商">
      <div className="wrap logos-inner">
        <div className="logos-row">
          <div className="logo-item sm"><img src="/logos/openai.svg" alt="" /><span>OpenAI</span></div>
          <div className="logo-item"><img src="/logos/deepseek.svg" alt="" /><span>DeepSeek</span></div>
          <div className="logo-item sm"><img src="/logos/bytedance.svg" alt="" /><span>ByteDance</span></div>
          <div className="logo-item"><img src="/logos/minimax.svg" alt="" /><span>MiniMax</span></div>
          <div className="logo-item wide"><img src="/logos/moss.svg" alt="" /><span>MOSS</span></div>
          <div className="logo-item"><img src="/logos/alibaba.svg" alt="" /><span>Alibaba</span></div>
          <div className="logo-item"><img src="/logos/sandai.svg" alt="" /><span>Sand.ai</span></div>
        </div>
      </div>
    </section>

<section className="section suite" id="clients">
      <div className="wrap">
        <div className="section-head">
          <div>
            <p className="kicker"><span className="line"></span> 01 / 桌面创作套件</p>
            <h2 className="section-title">把 AI 创作工作室，<br /><span className="heavy">装进你的桌面。</span></h2>
          </div>
          <p className="section-lead">三款桌面应用，分别覆盖图像、视频与声音创作。<br />同一个账号，同一份积分，选一款就能开始。</p>
        </div>
        <div className="suite-cards">
          <A className="suite-tile tile-image" href="/docs/image">
            <div className="tile-top"><span className="tile-icon"><img src="/home/app-image.png" alt="FutureAI Image 图标" /></span><span className="tile-meta"><b>01 / 图像</b><span>Windows · macOS</span></span></div>
            <h3>FutureAI Image</h3>
            <p>从文字到图像，多模型一站创作。支持参考图、画幅与分辨率设置。</p>
            <span className="tile-link">查看使用指南 <svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round"><path d="M4 10h12M11 5l5 5-5 5"/></svg></span>
          </A>
          <A className="suite-tile tile-video" href="/docs/video">
            <div className="tile-top"><span className="tile-icon"><img src="/home/app-video.png" alt="FutureAI Video 图标" /></span><span className="tile-meta"><b>02 / 视频</b><span>Windows · macOS</span></span></div>
            <h3>FutureAI Video</h3>
            <p>从首帧到尾帧，让角色、光影与动作保持一致。参考素材，一起入镜。</p>
            <span className="tile-link">查看使用指南 <svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round"><path d="M4 10h12M11 5l5 5-5 5"/></svg></span>
          </A>
          <A className="suite-tile tile-audio" href="/docs/audio">
            <div className="tile-top"><span className="tile-icon"><img src="/home/app-audio.png" alt="FutureAI Audio 图标" /></span><span className="tile-meta"><b>03 / 语音</b><span>Windows · macOS</span></span></div>
            <h3>FutureAI Audio</h3>
            <p>把文字变成自然的声音。内置多款音色，支持导出 WAV 音频。</p>
            <span className="tile-link">查看使用指南 <svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round"><path d="M4 10h12M11 5l5 5-5 5"/></svg></span>
          </A>
        </div>
        <div className="suite-note"><span><b>一个账号</b> · 同一份积分</span><span>下载客户端，填入平台 API Key 即可开始</span></div>
      </div>
    </section>

<section className="section" id="capabilities">
      <div className="wrap">
        <div className="section-head">
          <div>
            <p className="kicker"><span className="line"></span> 02 / 创作保障</p>
            <h2 className="section-title">你只管创作。<br /><span className="heavy">剩下的，交给我们。</span></h2>
          </div>
          <p className="section-lead">从参考素材、任务记录，到失败退款与透明计价——<br />创作背后的琐碎环节，已经提前替你处理好。</p>
        </div>

        <div className="bento">
          <article className="card task-card">
            <div className="card-top"><span className="card-label"><svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round"><circle cx="4" cy="10" r="1.7"/><circle cx="10" cy="4" r="1.7"/><circle cx="16" cy="10" r="1.7"/><path d="m5.3 8.8 3.4-3.4M5.3 11.2l3.4 3.4M11.3 5.4l3.4 3.4M11.3 14.6l3.4-3.4"/></svg> 任务记录</span><span className="chip chip-light">清晰可查</span></div>
            <h3>提交之后，<br className="mobile-br" />每一步都有回音。</h3>
            <p className="card-copy">提交、生成、完成，都有清晰的状态记录。不用一直守着，结果会保存在任务记录里。</p>
            <div className="task-window">
              <div className="tw-head"><span>任务编号 · task_e629…</span><span className="tw-status"><i></i> 处理中</span></div>
              <div className="steps">
                <div className="step done"><span className="sdot"></span><span className="stitle">已提交</span><span className="ssub">生成请求已收到</span></div>
                <div className="step now"><span className="sdot">2</span><span className="stitle">处理中</span><span className="ssub">正在生成 · 请稍候</span></div>
                <div className="step"><span className="sdot">3</span><span className="stitle">已完成</span><span className="ssub">可查看与下载结果</span></div>
              </div>
              <div className="tw-foot"><span><strong>任务记录</strong> · 随时回看</span><span><strong>失败退款</strong> · 自动退回</span></div>
            </div>
          </article>

          <article className="card refund-card">
            <div className="card-top"><span className="card-label"><svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round"><path d="M3.5 8.5A6.8 6.8 0 0 1 16 6M16.5 11.5A6.8 6.8 0 0 1 4 14"/><path d="M3.5 4.5v4h4M16.5 15.5v-4h-4"/></svg> 自动退款</span><span className="chip chip-light">全额退回</span></div>
            <h3>生成失败，积分自动回来。</h3>
            <p>任务失败或取消，提交时扣除的积分会自动全额退回，无需申请。</p>
            <div className="ledger">
              <div className="ledger-row"><span>提交任务</span><span className="mono">− 120 积分</span></div>
              <div className="ledger-row refund"><span>任务失败 · 自动退回</span><span className="mono"><span className="plus">+</span> 120 积分</span></div>
              <div className="ledger-foot"><span className="safe"><svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round"><path d="M10 2.5 16 5v4.6c0 3.7-2.4 6.3-6 7.9-3.6-1.6-6-4.2-6-7.9V5l6-2.5Z"/><path d="m7.3 10 1.9 1.9 3.4-3.4"/></svg>已回到可用余额</span><span className="mono" style={{ opacity: 0.45 }}>示意</span></div>
            </div>
          </article>

          <article className="card small-card">
            <div className="card-top"><div className="card-marker"><span className="mini-icon"><svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round"><rect x="4" y="2.8" width="12" height="14.4" rx="2"/><path d="M7 7h6M7 10h6M7 13h3"/></svg></span><span className="card-label">透明计价</span></div><span className="chip">实时公开</span></div>
            <h3>按需计费，心里有数。</h3>
            <p className="card-copy">图像、视频与语音的计费方式，都在模型广场公开。</p>
            <div className="small-visual price-list">
              <div className="price-row"><span className="price-type"><i className="pdot" style={{ background: '#b7ccff' }}></i>图像</span><span className="price-how">按次 / 按量</span></div>
              <div className="price-row"><span className="price-type"><i className="pdot" style={{ background: '#ff9464' }}></i>视频</span><span className="price-how">按秒</span></div>
              <div className="price-row"><span className="price-type"><i className="pdot" style={{ background: '#c9ef62' }}></i>语音</span><span className="price-how">按字符</span></div>
            </div>
          </article>

          <article className="card small-card">
            <div className="card-top"><div className="card-marker"><span className="mini-icon"><svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round"><path d="m10 2.8 7 3.8-7 3.8-7-3.8 7-3.8Z"/><path d="m3 10 7 3.8 7-3.8M3 13.5l7 3.8 7-3.8"/></svg></span><span className="card-label">多模态参考</span></div><span className="chip">多模态输入</span></div>
            <h3>参考素材，一步到位。</h3>
            <p className="card-copy">把参考图片、视频与音频交给模型，让生成从“像”开始。</p>
            <div className="small-visual">
              <div className="ref-files">
                <div className="file-chip"><span>图片</span><code>参考图片</code></div>
                <div className="file-chip"><span>视频</span><code>参考视频</code></div>
                <div className="file-chip"><span>音频</span><code>参考音频</code></div>
              </div>
              <p className="ref-note"><b>添加参考素材</b>，让作品更接近你的想法</p>
            </div>
          </article>

        </div>
      </div>
    </section>

<section className="dev-section guide-section" id="guide">
      <div className="wrap">
        <div className="dev-shell">
          <div className="dev-grid">
            <div>
              <p className="kicker"><span className="line"></span> 03 / 使用指南</p>
              <h2 className="dev-title">三步，<br /><span className="heavy">开始第一件作品。</span></h2>
              <p className="dev-lead">不用写代码。<br />下载客户端、填入 API Key、选择模型，三步就能开始。</p>
              <ul className="dev-list">
                <li><span className="check"><svg viewBox="0 0 12 12" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round"><path d="m2.5 6.2 2.1 2.1 4.9-4.9"/></svg></span>Windows 与 macOS 都可以使用</li>
                <li><span className="check"><svg viewBox="0 0 12 12" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round"><path d="m2.5 6.2 2.1 2.1 4.9-4.9"/></svg></span>一个账号，三款应用共用积分</li>
                <li><span className="check"><svg viewBox="0 0 12 12" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round"><path d="m2.5 6.2 2.1 2.1 4.9-4.9"/></svg></span>每一步都有对应的使用指南</li>
              </ul>
              <div><A className="dev-link" href="/docs">查看完整使用指南 <svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round"><path d="M4 10h12M11 5l5 5-5 5"/></svg></A></div>
            </div>

            <div className="guide-shell">
              <div className="guide-head"><span>快速开始</span><span>三步</span></div>
              <div className="guide-steps">
                <div className="guide-step"><span className="guide-num">01</span><div><h3>下载客户端</h3><p>在「使用指南」选择 FutureAI Image、Video 或 Audio，下载 Windows 或 macOS 版本。</p></div></div>
                <div className="guide-step"><span className="guide-num">02</span><div><h3>填入 API Key</h3><p>在控制台「API Keys」新建密钥；打开客户端「模型管理」，填入 API Key 和 API 域名。</p></div></div>
                <div className="guide-step"><span className="guide-num">03</span><div><h3>开始创作</h3><p>选一个模型，输入提示词；需要时加入参考素材，生成你的第一件作品。</p></div></div>
              </div>
              <div className="guide-foot"><span>Windows / macOS</span><span>按指南操作即可</span></div>
            </div>
          </div>
        </div>
      </div>
    </section>

    <section className="cta-wrap">
      <div className="wrap">
        <div className="cta">
          <div>
            <p className="kicker"><span className="line"></span> Next / 下一步</p>
            <h2>把下一个想法，<br /><span className="heavy">接到未来。</span></h2>
            <p>登录控制台管理账号与积分；<br />还没有账号？可以先了解咨询服务。</p>
            <div className="actions">
              <A className="btn btn-dark" href={loginHref}>登录控制台 <svg viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round"><path d="M4 10h12M11 5l5 5-5 5"/></svg></A>
              <A className="btn btn-light" href="/docs/consulting">了解咨询服务</A>
            </div>
          </div>
          <div className="orbit" aria-hidden="true">
            <div className="ring r1"></div><div className="ring r2"></div><div className="ring r3"></div>
            <img className="star" src="/home/logo-mark-lime.png" alt="" />
            <span className="sat s1"></span><span className="sat s2"></span>
            <span className="label">为下一次创作而生</span>
          </div>
        </div>
      </div>
    </section>
  </main>

  <footer className="footer">
    <div className="wrap">
      <div className="footer-top">
        <div className="footer-brand">
          <A className="brand" href="/"><img className="brand-logo" src="/home/logo-mark-front.png" alt="" width="40" height="40" /><span>FutureAI API</span></A>
          <p className="copyline">三款桌面应用，一套完整的 AI 创作体验。</p>
        </div>
        <div className="footer-links"><A href="/pricing">模型广场</A><A href="/docs">使用指南</A><A href="/docs/image">FutureAI Image</A><A href="/docs/video">FutureAI Video</A><A href="/docs/audio">FutureAI Audio</A><A href="/docs/contact">联系我们</A></div>
      </div>
      <div className="footer-bottom"><span>© 2026 FutureAI API · futureaiapi.com</span><span>为下一次创作而生</span></div>
    </div>
  </footer>
      </div>
    </div>
  )
}
