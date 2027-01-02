import { renderToString } from 'react-dom/server'
import { MemoryRouter } from 'react-router-dom'
import App from './App'

export function renderHome() {
  // MemoryRouter 在构建时无需 window。静态链接使用与 HashRouter 相同的地址。
  return renderToString(<MemoryRouter><App /></MemoryRouter>)
    .replace(/(<a\b[^>]*? href=")\//g, '$1#/')
}
