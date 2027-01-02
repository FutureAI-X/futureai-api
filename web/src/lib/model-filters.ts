import type { PricingModel } from '../types/pricing'
import { normalizeOwner } from './owner'

/** 筛选区里表示「全部」的哨兵值。 */
export const FILTER_ALL = '__all__'

export interface FilterOption {
  value: string
  label: string
  count?: number
}

/** 标签拆分：保留原始大小写，筛选时再统一转小写比较。 */
export function parseTags(tags?: string): string[] {
  if (!tags) return []
  return tags.split(',').map((tag) => tag.trim()).filter(Boolean)
}

export function tagKey(tag: string): string {
  return tag.trim().toLowerCase()
}

export interface ModelFilterState {
  search: string
  /** FILTER_ALL 或模型类型 */
  type: string
  /** FILTER_ALL 或小写标签键 */
  tag: string
  /** 归一化后的 owner 键；空数组表示不筛选 */
  owners: string[]
}

export function indexModels(models: PricingModel[]) {
  const types = new Set<string>()
  const tags = new Set<string>()
  const entries = models.map(model => {
    if (model.type) types.add(model.type)
    const keys = [...new Set(parseTags(model.tags).map(tagKey))]
    for (const key of keys) tags.add(key)
    const searchable = [model.name, model.owner, model.tags, model.description]
      .map(value => (value || '').toLowerCase())
    return { model, owner: normalizeOwner(model.owner), keys, searchable }
  })
  return { entries, types: [...types].sort(), tags: [...tags].sort() }
}

// 每个维度只受其它维度限制。单次遍历同时得到筛选结果和所有选项的数量。
export function filterModels(index: ReturnType<typeof indexModels>, filters: ModelFilterState) {
  const filteredModels: PricingModel[] = []
  const owners = new Map<string, number>()
  const types = new Map<string, number>()
  const tags = new Map<string, number>()
  const selectedOwners = new Set(filters.owners)
  const add = (counts: Map<string, number>, key: string) => counts.set(key, (counts.get(key) ?? 0) + 1)
  const query = filters.search.trim().toLowerCase()
  for (const { model, owner, keys, searchable } of index.entries) {
    if (query && !searchable.some(text => text.includes(query))) continue
    const ownerOK = !selectedOwners.size || selectedOwners.has(owner)
    const typeOK = filters.type === FILTER_ALL || model.type === filters.type
    const tagOK = filters.tag === FILTER_ALL || keys.includes(filters.tag)
    if (ownerOK && typeOK && tagOK) filteredModels.push(model)
    if (typeOK && tagOK) {
      add(owners, FILTER_ALL)
      add(owners, owner)
    }
    if (ownerOK && tagOK) {
      add(types, FILTER_ALL)
      if (model.type && model.type !== FILTER_ALL) add(types, model.type)
    }
    if (ownerOK && typeOK) {
      add(tags, FILTER_ALL)
      for (const key of keys) if (key !== FILTER_ALL) add(tags, key)
    }
  }
  return { filteredModels, owners, types, tags }
}
