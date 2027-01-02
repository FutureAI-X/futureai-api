import { readFile, writeFile, readdir } from 'node:fs/promises'
import { brotliCompressSync, gzipSync } from 'node:zlib'
import { build } from 'vite'
import { bootstrap } from './bootstrap.mjs'
import { prepareImages } from './images.mjs'

const { images, logos, assets } = await prepareImages()
const define = {
  __DOC_IMAGES__: JSON.stringify(Object.fromEntries(Object.entries(images).filter(([path]) => path.startsWith('/docs/')))),
  __HOME_IMAGES__: JSON.stringify(Object.fromEntries(Object.entries(images).filter(([path]) => path.startsWith('/home/')))),
  __LOGOS__: JSON.stringify(logos),
}
await build({ define, build: { manifest: true } })
for (const [path, bytes] of assets) await writeFile('dist/' + path, bytes)

// 使用与客户端相同的 Vite 配置和图片文件名。服务端渲染代码仅存在于构建目录。
await build({
  define, logLevel: 'warn',
  build: { ssr: 'src/prerender.tsx', outDir: 'node_modules/.tmp/ssg', copyPublicDir: false },
})
const { renderHome } = await import('../node_modules/.tmp/ssg/prerender.js')
const manifest = JSON.parse(await readFile('dist/.vite/manifest.json', 'utf8'))

// 只预加载当前路由的静态依赖，跳过 HTML 已经引用的公共模块。
function dependencies(entry, seen = new Set()) {
  if (seen.has(entry)) return []
  seen.add(entry)
  const { file, css = [], imports = [] } = manifest[entry]
  return [file, ...css, ...imports.flatMap(key => dependencies(key, seen))]
}
const base = new Set(dependencies('index.html'))
const files = {}
for (const [key, page] of Object.entries({
  login: 'Login.tsx', docs: 'Docs.tsx', pricing: 'Pricing.tsx',
  overview: 'dashboard/overview.ts', tools: 'dashboard/routes.ts', admin: 'admin/routes.ts', models: 'admin/Models.tsx',
})) {
  files[key] = dependencies('src/pages/' + page).filter(file => !base.has(file)).map(file => '/' + file)
}
files.images = manifest['index.html'].assets.filter(file => file.startsWith('assets/sample-')).map(file => '/' + file)

// 仅提示当前教程的首张图片。联系页二维码较大，保留懒加载以免拖慢首屏文字。
const contact = images['/docs/contact-qq-group.png']
if (contact?.fallback) files.contactOrigin = new URL(contact.src).origin
files.docsImages = {}
for (const [slug, file] of Object.entries({
  'api-key': 'api-key-entry', image: 'futureai-image-settings', video: 'futureai-video-settings',
  audio: 'futureai-audio-settings', payment: 'payment-alipay',
})) {
  files.docsImages['/docs/' + slug] = images['/docs/' + file + '.png']?.src
}

const home = renderHome().replace(/<link rel="preload"[^>]*>/g, '')
if (!home.includes('class="hero"') || !files.images.every(url => home.includes(url))) {
  throw new Error('首页预渲染未完成或资源与客户端构建不一致')
}
const script = '(' + bootstrap.toString() + ')(' + JSON.stringify(files) + ')'
const html = (await readFile('dist/index.html', 'utf8'))
  .replace('<title>', () => '<script id="boot">' + script + '</script>\n    <title>')
  .replace('<div id="root"></div>', () => '<div id="root"></div><template id="home">' + home + '</template>')
await writeFile('dist/index.html', html)

// Go Embed 将压缩副本随原件一起发布。旧浏览器和开发环境仍可使用原件。
for (const name of ['index.html', ...(await readdir('dist/assets')).map(file => 'assets/' + file)]) {
  if (!/\.(html|js|css|svg)$/.test(name)) continue
  const data = await readFile('dist/' + name)
  if (data.length < 1024) continue
  await writeFile('dist/' + name + '.br', brotliCompressSync(data))
  await writeFile('dist/' + name + '.gz', gzipSync(data, { level: 9 }))
}
