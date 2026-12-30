import { useState, type ReactNode } from 'react'
import { ChevronDown } from 'lucide-react'
import { cn } from '../lib/utils'
import { FILTER_ALL, type FilterOption } from '../lib/model-filters'
import { SidebarNote } from './SidebarNote'

function FilterChip(props: { option: FilterOption; active: boolean; onClick: () => void }) {
  return (
    <button
      type='button'
      onClick={props.onClick}
      className={cn('catalog-chip', props.active && 'active')}
      title={props.option.label}
    >
      <span className='truncate'>{props.option.label}</span>
      {props.option.count != null && <b>{props.option.count}</b>}
    </button>
  )
}

function FilterSectionShell(props: { title: string; children: ReactNode }) {
  const [open, setOpen] = useState(true)
  return (
    <div className='catalog-filter-group'>
      <button
        type='button'
        onClick={() => setOpen(!open)}
        className='catalog-filter-toggle'
        aria-expanded={open}
      >
        {props.title}
        <ChevronDown className={cn('transition-transform', open && 'rotate-180')} aria-hidden='true' />
      </button>
      {open && <div className='catalog-chips'>{props.children}</div>}
    </div>
  )
}

function FilterSection(props: {
  title: string
  value: string
  options: FilterOption[]
  onChange: (value: string) => void
}) {
  return (
    <FilterSectionShell title={props.title}>
      {props.options.map((option) => (
        <FilterChip
          key={option.value}
          option={option}
          active={props.value === option.value}
          onClick={() => props.onChange(option.value)}
        />
      ))}
    </FilterSectionShell>
  )
}

function MultiFilterSection(props: {
  title: string
  options: FilterOption[]
  selected: string[]
  onToggle: (value: string) => void
  onClear: () => void
}) {
  const all = props.options.find((option) => option.value === FILTER_ALL)
  const items = props.options.filter((option) => option.value !== FILTER_ALL)
  return (
    <FilterSectionShell title={props.title}>
      {all && <FilterChip option={all} active={props.selected.length === 0} onClick={props.onClear} />}
      {items.map((option) => (
        <FilterChip
          key={option.value || '__unknown_owner__'}
          option={option}
          active={props.selected.includes(option.value)}
          onClick={() => props.onToggle(option.value)}
        />
      ))}
    </FilterSectionShell>
  )
}

export interface PricingSidebarProps {
  ownerOptions: FilterOption[]
  ownerFilters: string[]
  onToggleOwner: (value: string) => void
  onClearOwners: () => void
  typeOptions: FilterOption[]
  typeFilter: string
  onTypeChange: (value: string) => void
  tagOptions: FilterOption[]
  tagFilter: string
  onTagChange: (value: string) => void
  hasActiveFilters: boolean
  onClearFilters: () => void
  className?: string
}

export function PricingSidebar(props: PricingSidebarProps) {
  return (
    <aside className={cn('catalog-filter side-panel', props.className)} aria-label='模型筛选'>
      <div className='catalog-filter-head side-head'>
        <div>
          <div className='eyebrow'><span className='dot'></span><span>Model catalog</span></div>
          <h2>筛选</h2>
        </div>
        <button
          type='button'
          onClick={props.onClearFilters}
          disabled={!props.hasActiveFilters}
          className='catalog-reset'
        >
          重置
        </button>
      </div>
      <FilterSection
        title='模型类型 · TYPE'
        value={props.typeFilter}
        options={props.typeOptions}
        onChange={props.onTypeChange}
      />
      <MultiFilterSection
        title='模型开发者 · DEVELOPER'
        options={props.ownerOptions}
        selected={props.ownerFilters}
        onToggle={props.onToggleOwner}
        onClear={props.onClearOwners}
      />
      <FilterSection
        title='模型标签 · TAG'
        value={props.tagFilter}
        options={props.tagOptions}
        onChange={props.onTagChange}
      />
      <SidebarNote kicker='Tip' title='不知道怎么选？' to='/docs/account-credits' action='查看计费说明'>先看计费规则，再决定也不迟。</SidebarNote>
    </aside>
  )
}
