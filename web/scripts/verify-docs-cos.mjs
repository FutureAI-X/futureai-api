// 手动上传后运行。生产构建只读清单，不依赖 COS 网络或账号凭据。
import { readdir, readFile, writeFile } from 'node:fs/promises'
import { digest, docsBase } from './images.mjs'
import uploaded from './docs-cos.json' with { type: 'json' }

const verified = {}
for (const name of (await readdir('public/docs')).sort()) {
  if (!name.endsWith('.png')) continue
  const local = await readFile('public/docs/' + name)
  const version = digest(local)
  try {
    const response = await fetch(docsBase + encodeURIComponent(name) + '?v=' + version, {
      redirect: 'error', signal: AbortSignal.timeout(15000),
    })
    if (!response.ok || !local.equals(Buffer.from(await response.arrayBuffer()))) {
      throw new Error('HTTP ' + response.status + '，未取得与本地相同的图片')
    }
    verified[name] = version
  } catch (error) {
    console.warn(name, error.message)
    // 网络故障时保留上次验证记录，构建时仍会核对本地摘要。
    if (uploaded[name]) verified[name] = uploaded[name]
    process.exitCode = 1
  }
}
await writeFile('scripts/docs-cos.json', JSON.stringify(verified, null, 2) + '\n')
