import { createHash } from 'node:crypto'
import { readdir, readFile } from 'node:fs/promises'
import sharp from 'sharp'
import uploaded from './docs-cos.json' with { type: 'json' }

export const docsBase = 'https://futureai-api-standard-1259136602.cos.ap-chengdu.myqcloud.com/web-static/futureai-api/'
export const digest = bytes => createHash('sha256').update(bytes).digest('hex').slice(0, 16)

// 比较解码后的像素，完全透明区域的 RGB 不参与显示。禁止缩放、调色或有损编码。
async function verify(original, encoded, name) {
  const decode = data => sharp(data).ensureAlpha().raw().toBuffer({ resolveWithObject: true })
  const [a, b] = await Promise.all([decode(original), decode(encoded)])
  if (a.info.width !== b.info.width || a.info.height !== b.info.height) {
    throw new Error(name + ' 尺寸变化')
  }
  if (a.data.equals(b.data)) return
  for (let i = 0; i < a.data.length; i += 4) {
    if (a.data[i + 3] !== b.data[i + 3] ||
        (a.data[i + 3] && a.data.readUInt32LE(i) !== b.data.readUInt32LE(i))) {
      throw new Error(name + ' 像素变化')
    }
  }
}

export async function prepareImages() {
  const assets = new Map()
  function emit(name, extension, bytes) {
    const hash = digest(bytes)
    const file = 'assets/' + name + '-' + hash + '.' + extension
    assets.set(file, bytes)
    return '/' + file
  }

  const images = {}
  for (const folder of ['docs', 'home']) {
    let before = 0
    let after = 0
    for (const name of (await readdir('public/' + folder)).sort()) {
      if (!name.endsWith('.png') || name === 'logo-mark-front.png') continue
      const path = '/' + folder + '/' + name
      const input = await readFile('public' + path)
      const { width, height, depth, pages, hasProfile } = await sharp(input).metadata()
      // 不丢弃动画、色彩配置或高位深数据。
      let output = input
      if (!hasProfile && depth === 'uchar' && (!pages || pages === 1)) {
        const webp = await sharp(input).webp({ lossless: true, quality: 100, effort: 6 }).toBuffer()
        if (webp.length < input.length) {
          await verify(input, webp, path)
          output = webp
        }
      }
      const src = emit(name.slice(0, -4), output === input ? 'png' : 'webp', output)
      // 只使用已核对的远端版本，避免本地更新后继续展示旧二维码。
      const version = folder === 'docs' ? digest(input) : undefined
      images[path] = version && uploaded[name] === version
        ? { src: docsBase + encodeURIComponent(name) + '?v=' + version, fallback: src, width, height }
        : { src, width, height }
      before += input.length
      after += output.length
    }
    console.log(folder + ' local PNG: ' + before + ' → ' + after + ' bytes')
  }

  // 保留矢量路径与 viewBox，把同屏使用的厂商标志放进同一个可缓存文件。
  const symbols = []
  const views = {}
  for (const file of (await readdir('public/logos')).sort()) {
    if (!/^[a-z0-9-]+\.svg$/.test(file)) continue
    const svg = await readFile('public/logos/' + file, 'utf8')
    const id = file.slice(0, -4)
    const root = svg.match(/<svg\b([^>]*)>([\s\S]*)<\/svg>/)
    const view = root?.[1].match(/viewBox="([^"]+)"/)?.[1]
    if (!view) throw new Error('SVG 缺少 viewBox: ' + file)
    views[id] = view
    const attributes = root[1].replace(/\s(?:width|height|xmlns|id)="[^"]*"/g, '')
    symbols.push('<symbol id="' + id + '"' + attributes + '>' + root[2] + '</symbol>')
  }
  const svg = '<svg xmlns="http://www.w3.org/2000/svg">' + symbols.join('') + '</svg>'
  const logos = { src: emit('logos', 'svg', Buffer.from(svg)), views }
  return { images, logos, assets }
}
