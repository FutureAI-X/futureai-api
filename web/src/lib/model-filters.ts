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

function matchesSearch(model: PricingModel, raw: string): boolean {
  const query = raw.trim().toLowerCase()
  if (!query) return true
  return (
    model.name.toLowerCase().includes(query) ||
    (model.owner || '').toLowerCase().includes(query) ||
    (model.tags || '').toLowerCase().includes(query) ||
    (model.description || '').toLowerCase().includes(query)
  )
}

// 每个维度只受其它维度限制。单次遍历同时得到筛选结果和所有选项的数量。
export function filterModels(models: PricingModel[], filters: ModelFilterState) {
  const filteredModels: PricingModel[] = []
  const owners = new Map<string, number>()
  const types = new Map<string, number>()
  const tags = new Map<string, number>()
  const selectedOwners = new Set(filters.owners)
  const add = (counts: Map<string, number>, key: string) => counts.set(key, (counts.get(key) ?? 0) + 1)
  for (const model of models) {
    if (!matchesSearch(model, filters.search)) continue
    const owner = normalizeOwner(model.owner)
    const keys = new Set(parseTags(model.tags).map(tagKey))
    const ownerOK = !selectedOwners.size || selectedOwners.has(owner)
    const typeOK = filters.type === FILTER_ALL || model.type === filters.type
    const tagOK = filters.tag === FILTER_ALL || keys.has(filters.tag)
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
