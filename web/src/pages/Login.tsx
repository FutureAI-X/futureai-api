import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { SiteHeader } from '../components/SiteHeader'

export function Login() {
  const navigate = useNavigate()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [isLoading, setIsLoading] = useState(false)
  const [error, setError] = useState('')

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setError('')
    setIsLoading(true)

    try {
      const res = await fetch('/api/auth/login', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({ username, password }),
      })

      const data = await res.json()

      if (data.success) {
        // 保存认证信息到 localStorage
        localStorage.setItem('token', data.data.token)
        localStorage.setItem('data_key', data.data.data_key)
        localStorage.setItem('user', JSON.stringify(data.data.user))
        // 跳转到主页
        navigate('/')
      } else {
        setError(data.message || '登录失败')
      }
    } catch {
      setError('网络错误，请稍后重试')
    } finally {
      setIsLoading(false)
    }
  }

  return (
    <div className='futureai-landing'>
      <div className='page'>
        <SiteHeader />
        <main className='login-page'>
          <div className='hero-grid-bg'></div>
          <div className='hero-glow-lime'></div>
          <div className='hero-glow-blue'></div>
          <div className='wrap login-layout'>
            <section className='login-copy'>
              <div className='eyebrow'><span className='dot'></span><span>Welcome back</span><span className='slash'>/</span><span>账号登录</span></div>
              <h1 className='login-title'><span className='heavy'><em>欢迎回来，</em></span>继续你的创作。</h1>
              <p className='login-lead'>登录你的 FutureAI 账号，回到图像、视频与声音的三款桌面应用。</p>
              <ul className='proof login-proof'>
                <li><span className='check'><svg viewBox='0 0 12 12' fill='none' stroke='currentColor' strokeWidth='1.8' strokeLinecap='round' strokeLinejoin='round'><path d='m2.5 6.2 2.1 2.1 4.9-4.9'/></svg></span>一个账号通用</li>
                <li><span className='check'><svg viewBox='0 0 12 12' fill='none' stroke='currentColor' strokeWidth='1.8' strokeLinecap='round' strokeLinejoin='round'><path d='m2.5 6.2 2.1 2.1 4.9-4.9'/></svg></span>同一份积分</li>
                <li><span className='check'><svg viewBox='0 0 12 12' fill='none' stroke='currentColor' strokeWidth='1.8' strokeLinecap='round' strokeLinejoin='round'><path d='m2.5 6.2 2.1 2.1 4.9-4.9'/></svg></span>三款桌面应用</li>
              </ul>
            </section>

            <section className='login-card' aria-label='登录'>
              <div className='eyebrow'><span className='dot'></span><span>Sign in</span><span className='slash'>/</span><span>登录</span></div>
              <h2 className='login-card-title'>登录你的账号</h2>
              <p className='login-card-sub'>输入账号和密码，回到你的创作桌面。</p>

              <form className='login-form' onSubmit={handleSubmit}>
                {error && <div className='login-error' role='alert'>{error}</div>}
                <div className='login-field'>
                  <label htmlFor='username'>用户名</label>
                  <input
                    id='username'
                    type='text'
                    placeholder='请输入用户名'
                    value={username}
                    onChange={(e) => setUsername(e.target.value)}
                    required
                    autoComplete='username'
                  />
                </div>
                <div className='login-field'>
                  <label htmlFor='password'>密码</label>
                  <input
                    id='password'
                    type='password'
                    placeholder='请输入密码'
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    required
                    autoComplete='current-password'
                  />
                </div>
                <button className='login-submit' type='submit' disabled={isLoading}>
                  {isLoading ? (
                    <>
                      <svg className='h-4 w-4 animate-spin' viewBox='0 0 24 24' fill='none' aria-hidden='true'>
                        <circle className='opacity-25' cx='12' cy='12' r='10' stroke='currentColor' strokeWidth='4' />
                        <path className='opacity-75' fill='currentColor' d='M4 12a8 8 0 0 1 8-8V0C5.373 0 0 5.373 0 12h4z' />
                      </svg>
                      登录中...
                    </>
                  ) : (
                    <>
                      登录
                      <svg viewBox='0 0 20 20' fill='none' stroke='currentColor' strokeWidth='1.7' strokeLinecap='round' strokeLinejoin='round' aria-hidden='true'><path d='M4 10h12M11 5l5 5-5 5'/></svg>
                    </>
                  )}
                </button>
              </form>

              <div className='login-note'>
                <strong>还没有账号？</strong>
                <p>本站不开放自助注册。购买咨询服务，赠送平台账号及等价值积分。</p>
                <Link to='/docs/consulting'>了解咨询服务 ↗</Link>
              </div>
              <Link className='login-back' to='/'>返回首页</Link>
            </section>
          </div>
        </main>
      </div>
    </div>
  )
}
