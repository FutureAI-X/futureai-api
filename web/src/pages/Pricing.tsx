import brand from '../assets/brand.webp'
import { useState, useEffect, useMemo, useCallback, useRef } from 'react'
import { Link } from 'react-router-dom'
import { Search, LayoutGrid, List, ChevronRight, SlidersHorizontal, X } from 'lucide-react'
import { cn } from '../lib/utils'
import { modelTypeLabel } from '../lib/model-type'
import { SiteHeader } from '../components/SiteHeader'
import { SiteBackdrop } from '../components/SiteBackdrop'
import { PricingSidebar } from '../components/PricingSidebar'
import { ModelDetailDialog } from '../components/ModelDetailDialog'
import type { PricingModel, PricingData } from '../types/pricing'
import { formatCredits } from '../lib/credits'
import {
  FILTER_ALL,
  matchesModelFilters,
  parseTags,
  tagKey,
  type FilterOption,
  type ModelFilterState,
} from '../lib/model-filters'
import { normalizeOwner, OWNER_UNKNOWN_LABEL } from '../lib/owner'
import { ownerLogoUrl } from '../lib/owner-logo'

function shortTypeLabel(value?: string) {
  return modelTypeLabel(value).replace(/（[^）]*）/g, '')
}

function typeTone(type?: string) {
  if (type === 'video') return 'video'
  if (type === 'tts' || type === 'asr') return 'audio'
  return 'image'
}

function ModelCard({ model, onOpen }: { model: PricingModel; onOpen: (model: PricingModel) => void }) {
  const creditRule = model.credit_rule
  const videoRule = model.video_credit_rule
  const audioRule = model.audio_credit_rule
  const perToken = creditRule?.rule_type === 'per_token'
  const minCredits = creditRule
    ? Math.min(creditRule.base_credits, ...(creditRule.items ?? []).map((i) => i.credits))
    : 0

  const rate = videoRule?.rates?.reduce((min, item) => {
    const value = item.output_credits_per_second_no_ref || item.output_credits_per_second_with_ref || 0
    return value > 0 ? Math.min(min, value) : min
  }, Number.POSITIVE_INFINITY)
  const minVideoRate = Number.isFinite(rate) ? rate : null

  let price: { value: string; unit: string; billing: string } | null = null
  if (audioRule) {
    price = {
      value: formatCredits(audioRule.credits_per_10k_chars ?? 0),
      unit: '积分 / 万字',
      billing: '按字符计费',
    }
  } else if (videoRule) {
    price = {
      value: minVideoRate != null ? formatCredits(minVideoRate) : '按秒',
      unit: minVideoRate != null ? '积分 / 秒起' : '视频计费',
      billing: '按秒计费',
    }
  } else if (perToken) {
    price = { value: '按 Token', unit: '三段计费', billing: '按 Token 计费' }
  } else if (creditRule) {
    price = { value: formatCredits(minCredits), unit: '积分 / 次起', billing: '按次计费' }
  }

  const ownerLabel = model.owner?.trim() || OWNER_UNKNOWN_LABEL
  const logoUrl = ownerLogoUrl(model.owner)
  const ownerInitial = ownerLabel.charAt(0).toUpperCase()
  const typeLabel = model.type ? shortTypeLabel(model.type) : ''

  const handleOpen = () => {
    if (window.getSelection()?.toString()) return
    onOpen(model)
  }

  return (
    <article className='model-card' onClick={handleOpen}>
      <div className='mc-top'>
        <span className='mc-owner'>
          {logoUrl ? <img src={logoUrl} alt='' /> : <span className='mc-owner-fallback'>{ownerInitial}</span>}
          {ownerLabel}
        </span>
        {typeLabel ? <span className={`mc-type ${typeTone(model.type)}`}>{typeLabel}</span> : null}
      </div>
      <h3 className='mc-name'>{model.name}</h3>
      <p className='mc-desc'>{model.description || '暂无描述'}</p>
      <div className='mc-bottom'>
        {price && (
          <div className='mc-price-row'>
            <span className='mc-price'>{price.value}<span className='unit'>{price.unit}</span></span>
            <span className='mc-billing'>{price.billing}</span>
          </div>
        )}
        <button
          type='button'
          className='mc-link'
          onClick={(event) => { event.stopPropagation(); handleOpen() }}
        >
          查看计费详情 <ChevronRight aria-hidden='true' />
        </button>
      </div>
    </article>
  )
}

export function Pricing() {
  const [data, setData] = useState<PricingData | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [search, setSearch] = useState('')
  const [tagFilter, setTagFilter] = useState(FILTER_ALL)
  const [typeFilter, setTypeFilter] = useState(FILTER_ALL)
  const [ownerFilters, setOwnerFilters] = useState<string[]>([])
  const [mobileFilterOpen, setMobileFilterOpen] = useState(false)
  const [viewMode, setViewMode] = useState<'card' | 'list'>('card')
  const [detail, setDetail] = useState<PricingModel | null>(null)

  // 必须是稳定引用：ModelDetailDialog 的 Escape 监听以 onClose 为依赖
  const closeDetail = useCallback(() => setDetail(null), [])

  // 获取定价数据
  useEffect(() => {
    fetch('/api/pricing')
      .then((res) => res.json())
      .then((res) => {
        if (res.success) {
          setData(res.data)
        } else {
          setError(res.message || '获取数据失败')
        }
      })
      .catch(() => setError('网络错误'))
      .finally(() => setLoading(false))
  }, [])

  const sourceModels = useMemo(() => data?.models || [], [data?.models])

  // 动态计数：计算某一组筛选条件下的模型数。
  // 调用方通过 overrides 覆盖要统计的维度，实现「忽略本区自身选择」。
  const matchesWith = useCallback((overrides: Partial<ModelFilterState>) => {
    const filters: ModelFilterState = {
      search,
      type: typeFilter,
      tag: tagFilter,
      owners: ownerFilters,
      ...overrides,
    }
    return sourceModels.filter((model) => matchesModelFilters(model, filters))
  }, [sourceModels, search, typeFilter, tagFilter, ownerFilters])

  // 过滤模型
  const filteredModels = useMemo(() => {
    const filters: ModelFilterState = {
      search,
      type: typeFilter,
      tag: tagFilter,
      owners: ownerFilters,
    }
    return sourceModels.filter((model) => matchesModelFilters(model, filters))
  }, [sourceModels, search, typeFilter, tagFilter, ownerFilters])

  // 开发者分组：key 归一化，label 取出现次数最多的原始写法
  const ownerFacets = useMemo(() => {
    const map = new Map<string, {
      key: string
      firstLabel: string
      labels: Map<string, number>
      order: number
    }>()

    sourceModels.forEach((model, order) => {
      const key = normalizeOwner(model.owner)
      const raw = (model.owner || '').trim()
      let facet = map.get(key)
      if (!facet) {
        facet = { key, firstLabel: raw, labels: new Map<string, number>(), order }
        map.set(key, facet)
      }
      if (raw) facet.labels.set(raw, (facet.labels.get(raw) || 0) + 1)
    })

    return Array.from(map.values())
      .sort((a, b) => a.order - b.order)
      .map((facet) => {
        let label = facet.firstLabel || OWNER_UNKNOWN_LABEL
        let best = 0
        facet.labels.forEach((count, raw) => {
          if (count > best) {
            best = count
            label = raw
          }
        })
        return { key: facet.key, label }
      })
  }, [sourceModels])

  // 各筛选项的数量都按「其它已选条件」动态统计，避免多选时出现 0 结果。
  const ownerOptions: FilterOption[] = useMemo(() => [
    { value: FILTER_ALL, label: '全部开发者', count: matchesWith({ owners: [] }).length },
    ...ownerFacets.map((facet) => ({
      value: facet.key,
      label: facet.label,
      count: matchesWith({ owners: [facet.key] }).length,
    })),
  ], [ownerFacets, matchesWith])

  const typeOptions: FilterOption[] = useMemo(() => {
    const presentTypes = Array.from(
      new Set(sourceModels.map((m) => m.type).filter((t): t is string => !!t))
    ).sort()
    return [
      { value: FILTER_ALL, label: '全部类型', count: matchesWith({ type: FILTER_ALL }).length },
      ...presentTypes.map((type) => ({
        value: type,
        label: modelTypeLabel(type),
        count: matchesWith({ type }).length,
      })),
    ]
  }, [sourceModels, matchesWith])

  const tagOptions: FilterOption[] = useMemo(() => {
    const tags = Array.from(
      new Set(sourceModels.flatMap((m) => parseTags(m.tags).map(tagKey)))
    ).sort()
    return [
      { value: FILTER_ALL, label: '全部标签', count: matchesWith({ tag: FILTER_ALL }).length },
      ...tags.map((tag) => ({
        value: tag,
        label: tag,
        count: matchesWith({ tag }).length,
      })),
    ]
  }, [sourceModels, matchesWith])

  const toggleOwner = useCallback((key: string) => {
    setOwnerFilters((prev) => (
      prev.includes(key) ? prev.filter((item) => item !== key) : [...prev, key]
    ))
  }, [])

  const clearOwners = useCallback(() => setOwnerFilters([]), [])

  // 清除所有筛选
  const clearFilters = useCallback(() => {
    setSearch('')
    setTagFilter(FILTER_ALL)
    setTypeFilter(FILTER_ALL)
    setOwnerFilters([])
  }, [])

  const hasActiveFilters = search !== ''
    || tagFilter !== FILTER_ALL
    || typeFilter !== FILTER_ALL
    || ownerFilters.length > 0

  const activeFilterCount = (tagFilter !== FILTER_ALL ? 1 : 0)
    + (typeFilter !== FILTER_ALL ? 1 : 0)
    + (ownerFilters.length > 0 ? 1 : 0)

  useEffect(() => {
    if (!mobileFilterOpen) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setMobileFilterOpen(false)
    }
    const previousOverflow = document.body.style.overflow
    document.addEventListener('keydown', onKey)
    document.body.style.overflow = 'hidden'
    return () => {
      document.removeEventListener('keydown', onKey)
      document.body.style.overflow = previousOverflow
    }
  }, [mobileFilterOpen])

  const searchRef = useRef<HTMLInputElement>(null)
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault()
        searchRef.current?.focus()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])


  if (loading) {
    return (
      <div className='futureai-landing'><div className='page'>
        <SiteHeader />
        <SiteBackdrop />
        <main className='catalog-page'><div className='wrap catalog-hero'><div className='eyebrow'><span className='dot'></span><span>Model catalog</span></div><h1 className='catalog-title'>模型广场</h1><div className='mt-8 grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3'>{Array.from({ length: 6 }).map((_, i) => <div key={i} className='h-56 animate-pulse rounded-3xl bg-muted/70' />)}</div></div></main>
      </div></div>
    )
  }

  if (error) {
    return (
      <div className='futureai-landing'><div className='page'>
        <SiteHeader />
        <SiteBackdrop />
        <main className='catalog-page'><div className='wrap catalog-hero'><h1 className='catalog-title'>模型广场</h1><div className='mt-8 rounded-3xl border border-border bg-card p-10 text-center'><p className='text-lg font-medium text-destructive'>{error}</p><button onClick={() => window.location.reload()} className='btn btn-dark mt-5'>重试</button></div></div></main>
      </div></div>
    )
  }

  const totalCount = sourceModels.length
  const ownerCount = ownerFacets.length
  const typeCount = new Set(sourceModels.map((model) => model.type).filter(Boolean)).size

  return (
    <div className='futureai-landing'>
      <div className='page'>
        <SiteHeader />
        <SiteBackdrop />

        <main className='catalog-page'>
          <section className='wrap catalog-hero'>
            <div className='eyebrow'><span className='dot'></span><span>Model catalog</span><span className='slash'>/</span><span>模型目录</span></div>
            <div className='catalog-top'>
              <div>
                <h1 className='catalog-title'>模型广场</h1>
                <p className='catalog-lead'>{totalCount} 个可用模型，按你的创作方式挑选。<br />图像、视频与声音，<strong>价格和计费方式</strong>都明明白白。</p>
              </div>
              <div className='catalog-stats' aria-label='模型目录概览'>
                <div className='catalog-stat'><b>{totalCount}</b><span>个可用模型</span></div>
                <div className='catalog-stat'><b>{ownerCount}</b><span>家模型团队</span></div>
                <div className='catalog-stat'><b>{typeCount}</b><span>种创作模态</span></div>
              </div>
            </div>
            <div className='catalog-search-row'>
              <div className='catalog-search'>
                <Search aria-hidden='true' />
                <input
                  ref={searchRef}
                  type='search'
                  aria-label='搜索模型'
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  placeholder='搜索模型名称、开发者或类型...'
                />
                {search ? (
                  <button type='button' className='catalog-search-clear' onClick={() => setSearch('')}>清除</button>
                ) : <kbd>⌘ K</kbd>}
              </div>
              <span className='catalog-queryhint'><b>{filteredModels.length}</b> 个模型 · 价格实时同步</span>
            </div>
            <div className='catalog-types' aria-label='按类型快速筛选'>
              {typeOptions.map((option) => {
                const active = typeFilter === option.value
                const text = option.value === FILTER_ALL ? '全部' : shortTypeLabel(option.value)
                return (
                  <button
                    key={option.value}
                    type='button'
                    className={cn('catalog-type', active && 'active')}
                    aria-pressed={active}
                    onClick={() => setTypeFilter(option.value)}
                  >
                    {option.value !== FILTER_ALL && <i className={typeTone(option.value) === 'video' ? 'sky' : typeTone(option.value) === 'audio' ? 'orange' : ''}></i>}
                    {text} <b>{option.count}</b>
                  </button>
                )
              })}
            </div>
          </section>

          <div className='wrap catalog-body'>
            <PricingSidebar
              ownerOptions={ownerOptions}
              ownerFilters={ownerFilters}
              onToggleOwner={toggleOwner}
              onClearOwners={clearOwners}
              typeOptions={typeOptions}
              typeFilter={typeFilter}
              onTypeChange={setTypeFilter}
              tagOptions={tagOptions}
              tagFilter={tagFilter}
              onTagChange={setTagFilter}
              hasActiveFilters={hasActiveFilters}
              onClearFilters={clearFilters}
              className='catalog-filter-desktop'
            />

            <section className='catalog-results' aria-label='模型列表'>
              <div className='catalog-results-bar'>
                <span className='catalog-result-count'>
                  共 <b>{filteredModels.length}</b> 个模型
                  {filteredModels.length !== totalCount && <span>/ {totalCount}</span>}
                  <span>MODELS</span>
                </span>
                <div className='catalog-view' aria-label='视图切换'>
                  <button type='button' className={viewMode === 'card' ? 'active' : undefined} aria-pressed={viewMode === 'card'} onClick={() => setViewMode('card')}><LayoutGrid aria-hidden='true' />卡片</button>
                  <button type='button' className={viewMode === 'list' ? 'active' : undefined} aria-pressed={viewMode === 'list'} onClick={() => setViewMode('list')}><List aria-hidden='true' />列表</button>
                </div>
                <button
                  type='button'
                  className='catalog-mobile-filter'
                  onClick={() => setMobileFilterOpen(true)}
                >
                  <SlidersHorizontal aria-hidden='true' size={14} />
                  筛选
                  {activeFilterCount > 0 && <span className='ml-1 rounded-full bg-foreground px-1.5 text-[10px] text-background'>{activeFilterCount}</span>}
                </button>
              </div>

              {filteredModels.length === 0 ? (
                <div className='rounded-3xl border border-dashed border-border bg-card/60 px-6 py-20 text-center'>
                  <p className='text-muted-foreground text-lg'>没有找到匹配的模型</p>
                  {hasActiveFilters && <button onClick={clearFilters} className='mt-2 text-sm text-primary underline underline-offset-2'>清除筛选条件</button>}
                </div>
              ) : viewMode === 'card' ? (
                <div className='model-grid'>
                  {filteredModels.map((model) => <ModelCard key={model.id} model={model} onOpen={setDetail} />)}
                </div>
              ) : (
                <div className='model-list'>
                  <table>
                    <thead><tr><th>模型</th><th>类型</th><th>开发者</th><th>计费方式</th><th style={{ textAlign: 'right' }}>操作</th></tr></thead>
                    <tbody>
                      {filteredModels.map((model) => {
                        const creditRule = model.credit_rule
                        return (
                          <tr key={model.id} onClick={() => { if (window.getSelection()?.toString()) return; setDetail(model) }}>
                            <td><span className='font-mono font-medium'>{model.name}</span></td>
                            <td>{model.type ? <span className={`mc-type ${typeTone(model.type)}`}>{shortTypeLabel(model.type)}</span> : '-'}</td>
                            <td>{model.owner?.trim() || OWNER_UNKNOWN_LABEL}</td>
                            <td>{model.audio_credit_rule ? '按字符计费' : model.video_credit_rule ? '按秒计费' : creditRule?.rule_type === 'per_token' ? '按 Token 计费' : creditRule ? `${formatCredits(creditRule.base_credits)} 积分/次` : '-'}</td>
                            <td style={{ textAlign: 'right' }}><button type='button' onClick={(event) => { event.stopPropagation(); setDetail(model) }} className='text-xs font-medium underline underline-offset-2'>详情</button></td>
                          </tr>
                        )
                      })}
                    </tbody>
                  </table>
                </div>
              )}
            </section>
          </div>
        </main>

        {mobileFilterOpen && (
          <div className='fixed inset-0 z-[100] xl:hidden'>
            <div className='absolute inset-0 bg-black/40 backdrop-blur-sm' onClick={() => setMobileFilterOpen(false)} />
            <div className='absolute inset-x-0 bottom-0 flex max-h-[85dvh] flex-col rounded-t-2xl border-t border-border bg-background p-4 shadow-2xl'>
              <div className='mb-2 flex shrink-0 items-center justify-between'>
                <h2 className='text-base font-bold'>筛选</h2>
                <button type='button' onClick={() => setMobileFilterOpen(false)} aria-label='关闭筛选' className='rounded-lg p-1.5'><X className='size-4' /></button>
              </div>
              <div className='min-h-0 flex-1 overflow-y-auto'>
                <PricingSidebar
                  ownerOptions={ownerOptions}
                  ownerFilters={ownerFilters}
                  onToggleOwner={toggleOwner}
                  onClearOwners={clearOwners}
                  typeOptions={typeOptions}
                  typeFilter={typeFilter}
                  onTypeChange={setTypeFilter}
                  tagOptions={tagOptions}
                  tagFilter={tagFilter}
                  onTagChange={setTagFilter}
                  hasActiveFilters={hasActiveFilters}
                  onClearFilters={clearFilters}
                  className='catalog-filter-in-drawer'
                />
              </div>
              <button type='button' onClick={() => setMobileFilterOpen(false)} className='btn btn-dark mt-3 w-full'>查看 {filteredModels.length} 个模型</button>
            </div>
          </div>
        )}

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

        <ModelDetailDialog model={detail} onClose={closeDetail} />
      </div>
    </div>
  )
}
