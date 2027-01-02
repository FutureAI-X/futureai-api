import { ownerLogoUrl } from '../lib/owner-logo'

// 开发服务器沿用 public/logos 下的单个文件。
const logos = typeof __LOGOS__ === 'undefined' ? undefined : __LOGOS__

export function OwnerLogo({ name }: { name: string }) {
  const url = ownerLogoUrl(name)
  if (!url) return null
  const id = url.split('/').pop()!.replace(/\.svg$/, '')
  const viewBox = logos?.views[id]
  if (!logos || !viewBox) return <img loading="lazy" src={url} alt="" />
  return (
    <svg aria-hidden="true" viewBox={viewBox} color="black">
      <use href={logos.src + '#' + id} />
    </svg>
  )
}
