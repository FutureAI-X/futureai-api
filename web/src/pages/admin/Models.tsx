import { useState, useEffect, useCallback, useRef } from 'react'
import {
  Plus,
  Pencil,
  Trash2,
  Power,
  PowerOff,
  Loader2,
  X,
  Coins,
  Link2,
  Settings2,
  GripVertical,
  RotateCcw,
} from 'lucide-react'
import { cn } from '../../lib/utils'
import { MODEL_TYPE_OPTIONS, modelTypeLabel } from '../../lib/model-type'
import {
  getModels,
  createModel,
  updateModel,
  updateModelStatus,
  deleteModel,
  updateModelParamSpec,
  reorderModels,
  resetModelOrder,
  type AdminModel,
} from '../../api/admin-model'
import { ConfirmDialog } from '../../components/admin/ConfirmDialog'
import { CreditRuleManager } from '../../components/admin/CreditRuleManager'
import { ModelEndpointManager } from '../../components/admin/ModelEndpointManager'
import { VideoCreditRuleManager } from '../../components/admin/VideoCreditRuleManager'
import { AudioCreditRuleManager } from '../../components/admin/AudioCreditRuleManager'

const STATUS_CONFIG: Record<number, { label: string; className: string }> = {
  1: { label: '正常', className: 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400' },
  2: { label: '已禁用', className: 'bg-red-500/10 text-red-600 dark:text-red-400' },
}

const DEFAULT_PARAM_SPEC = {
  params: [
    {
      key: 'prompt',
      widget: 'textarea',
      label: '提示词',
      group: 'basic',
      required: true,
      min_length: 1,
      max_length: 2000,
    },
  ],
}

// 视频模型的起始模板。参考媒体默认不开放，管理员按需补充 ref_images / ref_audios / ref_videos。
// 分辨率档位需要与计费价目表保持一致，否则保存任一边时都会被服务端拒绝。
const DEFAULT_VIDEO_PARAM_SPEC = {
  version: 1,
  params: [
    { key: 'prompt', widget: 'textarea', required: true, max_length: 2000 },
    { key: 'resolution', widget: 'segmented', required: true, options: ['480P', '768P', '2K'] },
    { key: 'duration', widget: 'number', required: true, min: 4, max: 15, step: 1, integer: true },
    { key: 'ratio', widget: 'segmented', required: true, options: ['16:9', '9:16', 'adaptive'] },
  ],
}

// 语音合成模型的起始模板。内置音色写在 options 里；自定义音色以后再加。
const DEFAULT_TTS_PARAM_SPEC = {
  version: 1,
  params: [
    { key: 'text', widget: 'textarea', required: true, max_length: 10000, count_mode: 'cjk_weighted' },
    {
      key: 'voice',
      widget: 'voice',
      required: false,
      voice_types: ['builtin'],
      options: ['stella', 'tide'],
      default: { type: 'builtin', id: 'stella' },
    },
  ],
}

export function AdminModels() {
  const [models, setModels] = useState<AdminModel[]>([])
  const [loading, setLoading] = useState(true)

  // 弹框
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [editRow, setEditRow] = useState<AdminModel | null>(null)
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [deleteRow, setDeleteRow] = useState<AdminModel | null>(null)
  const [creditOpen, setCreditOpen] = useState(false)
  const [creditRow, setCreditRow] = useState<AdminModel | null>(null)
  const [videoCreditOpen, setVideoCreditOpen] = useState(false)
  const [videoCreditRow, setVideoCreditRow] = useState<AdminModel | null>(null)
  const [audioCreditOpen, setAudioCreditOpen] = useState(false)
  const [audioCreditRow, setAudioCreditRow] = useState<AdminModel | null>(null)
  const [endpointOpen, setEndpointOpen] = useState(false)
  const [endpointRow, setEndpointRow] = useState<AdminModel | null>(null)
  const [actionLoading, setActionLoading] = useState(false)

  // 排序：dragIdRef 是当前拖动的行（用 ref 避免 dragstart 后首个 dragover 读到旧 state），
  // overId 是鼠标悬停的目标行。
  const dragIdRef = useRef<number | null>(null)
  // 用 ref 而不是只靠 state：连续快速拖拽/按键时，第二次操作可能发生在
  // setOrderSaving 重渲染之前，仅看 state 会同时发出两个排序请求。
  const orderSavingRef = useRef(false)
  const [overId, setOverId] = useState<number | null>(null)
  const [orderSaving, setOrderSaving] = useState(false)
  const [orderError, setOrderError] = useState('')

  // 参数配置
  const [paramOpen, setParamOpen] = useState(false)
  const [paramRow, setParamRow] = useState<AdminModel | null>(null)
  const [paramText, setParamText] = useState('')
  const [paramError, setParamError] = useState('')
  const [paramSaving, setParamSaving] = useState(false)

  // 表单
  const [formName, setFormName] = useState('')
  const [formOwner, setFormOwner] = useState('')
  const [formDesc, setFormDesc] = useState('')
  const [formTags, setFormTags] = useState('')
  const [formType, setFormType] = useState<string>(MODEL_TYPE_OPTIONS[0].value)
  const [formError, setFormError] = useState('')
  const [formSaving, setFormSaving] = useState(false)

  const loadModels = useCallback(async () => {
    setLoading(true)
    try {
      const res = await getModels()
      if (res.success) setModels(res.data || [])
    } catch { /* ignore */ }
    finally { setLoading(false) }
  }, [])

  useEffect(() => { loadModels() }, [loadModels])

  const persistOrder = async (next: AdminModel[]) => {
    if (orderSavingRef.current) return
    orderSavingRef.current = true
    const previous = models
    setModels(next)
    setOrderSaving(true)
    setOrderError('')
    try {
      const res = await reorderModels(next.map((m) => m.id))
      if (!res.success) {
        setOrderError(res.message || '排序保存失败')
        setModels(previous)
        await loadModels()
      }
    } catch {
      setOrderError('排序保存失败，请重试')
      setModels(previous)
      await loadModels()
    } finally {
      orderSavingRef.current = false
      setOrderSaving(false)
    }
  }

  const moveModelTo = (fromId: number, toId: number) => {
    if (fromId === toId) return
    const fromIndex = models.findIndex((m) => m.id === fromId)
    const toIndex = models.findIndex((m) => m.id === toId)
    if (fromIndex < 0 || toIndex < 0) return
    const next = [...models]
    const [moved] = next.splice(fromIndex, 1)
    next.splice(toIndex, 0, moved)
    persistOrder(next)
  }

  const moveModelByOffset = (id: number, offset: number) => {
    const index = models.findIndex((m) => m.id === id)
    const target = index + offset
    if (index < 0 || target < 0 || target >= models.length) return
    const next = [...models]
    const [moved] = next.splice(index, 1)
    next.splice(target, 0, moved)
    persistOrder(next)
  }

  const handleResetOrder = async () => {
    if (orderSavingRef.current) return
    orderSavingRef.current = true
    setOrderSaving(true)
    setOrderError('')
    try {
      const res = await resetModelOrder()
      if (!res.success) {
        setOrderError(res.message || '恢复默认排序失败')
        return
      }
      await loadModels()
    } catch {
      setOrderError('恢复默认排序失败，请重试')
    } finally {
      orderSavingRef.current = false
      setOrderSaving(false)
    }
  }

  const openCreate = () => {
    setEditRow(null)
    setFormName(''); setFormOwner('')
    setFormDesc(''); setFormTags('')
    setFormType(MODEL_TYPE_OPTIONS[0].value)
    setFormError('')
    setDrawerOpen(true)
  }

  const openEdit = (m: AdminModel) => {
    setEditRow(m)
    setFormName(m.name); setFormOwner(m.owner)
    setFormDesc(m.description); setFormTags(m.tags || '')
    // 老数据 type 可能为空，回落到第一个选项，避免下拉框显示成空白
    setFormType(m.type || MODEL_TYPE_OPTIONS[0].value)
    setFormError('')
    setDrawerOpen(true)
  }

  const handleSave = async () => {
    if (!formName.trim()) { setFormError('模型ID不能为空'); return }
    if (!formOwner.trim()) { setFormError('模型开发者不能为空'); return }
    if (!formType) { setFormError('请选择模型类型'); return }

    setFormSaving(true); setFormError('')
    try {
      if (editRow) {
        const data: Record<string, string> = {}
        if (formName !== editRow.name) data.name = formName
        if (formOwner !== editRow.owner) data.owner = formOwner
        if (formDesc !== editRow.description) data.description = formDesc
        if (formTags !== (editRow.tags || '')) data.tags = formTags
        if (formType !== (editRow.type || '')) data.type = formType
        const res = await updateModel(editRow.id, data)
        if (!res.success) { setFormError(res.message || '更新失败'); return }
      } else {
        const res = await createModel({
          name: formName, owner: formOwner,
          description: formDesc, tags: formTags, type: formType,
        })
        if (!res.success) { setFormError(res.message || '创建失败'); return }
      }
      setDrawerOpen(false); loadModels()
    } catch { setFormError('网络错误') }
    finally { setFormSaving(false) }
  }

  const openParam = (m: AdminModel) => {
    setParamRow(m)
    const fallback = m.type === 'video'
      ? DEFAULT_VIDEO_PARAM_SPEC
      : m.type === 'tts'
        ? DEFAULT_TTS_PARAM_SPEC
        : DEFAULT_PARAM_SPEC
    setParamText(JSON.stringify(m.param_spec ?? fallback, null, 2))
    setParamError('')
    setParamOpen(true)
  }

  const formatParam = () => {
    try {
      const parsed = JSON.parse(paramText)
      setParamText(JSON.stringify(parsed, null, 2))
      setParamError('')
    } catch {
      setParamError('JSON 格式不正确')
    }
  }

  const handleSaveParam = async () => {
    if (!paramRow) return
    let parsed: Record<string, unknown> | null = null
    if (paramText.trim()) {
      try {
        parsed = JSON.parse(paramText)
      } catch {
        setParamError('JSON 格式不正确')
        return
      }
    }
    setParamSaving(true)
    setParamError('')
    try {
      const res = await updateModelParamSpec(paramRow.id, parsed)
      if (!res.success) { setParamError(res.message || '保存失败'); return }
      setParamOpen(false)
      setParamRow(null)
      loadModels()
    } catch {
      setParamError('网络错误')
    } finally {
      setParamSaving(false)
    }
  }

  const handleClearParam = async () => {
    if (!paramRow) return
    setParamSaving(true)
    setParamError('')
    try {
      const res = await updateModelParamSpec(paramRow.id, null)
      if (!res.success) { setParamError(res.message || '清除失败'); return }
      setParamOpen(false)
      setParamRow(null)
      loadModels()
    } catch {
      setParamError('网络错误')
    } finally {
      setParamSaving(false)
    }
  }

  const handleToggle = async (m: AdminModel) => {
    setActionLoading(true)
    try {
      await updateModelStatus(m.id, m.status === 1 ? 2 : 1)
      loadModels()
    } catch { /* ignore */ }
    finally { setActionLoading(false) }
  }

  const handleDeleteConfirm = async () => {
    if (!deleteRow) return
    setActionLoading(true)
    try {
      await deleteModel(deleteRow.id)
      setDeleteOpen(false); setDeleteRow(null); loadModels()
    } catch { /* ignore */ }
    finally { setActionLoading(false) }
  }

  // ESC
  useEffect(() => {
    if (drawerOpen || deleteOpen || paramOpen) document.body.style.overflow = 'hidden'
    else document.body.style.overflow = ''
    return () => { document.body.style.overflow = '' }
  }, [drawerOpen, deleteOpen, paramOpen])

  useEffect(() => {
    const handleEsc = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      if (deleteOpen) setDeleteOpen(false)
      else if (drawerOpen) setDrawerOpen(false)
      else if (paramOpen) setParamOpen(false)
    }
    document.addEventListener('keydown', handleEsc)
    return () => document.removeEventListener('keydown', handleEsc)
  }, [drawerOpen, deleteOpen, paramOpen])

  return (
    <div data-page-fill className='flex h-full min-h-0 flex-col gap-6'>
      <div className='flex shrink-0 items-center justify-between'>
        <div>
          <h2 className='text-2xl font-bold tracking-tight'>模型管理</h2>
          <p className='text-muted-foreground mt-1 text-sm'>管理系统可用的 AI 模型</p>
        </div>
        <div className='flex items-center gap-2'>
          <button
            onClick={handleResetOrder}
            disabled={orderSaving}
            className='border-border/60 hover:bg-muted inline-flex h-9 items-center justify-center gap-2 rounded-lg border px-4 text-sm font-medium transition-colors disabled:opacity-50'
          >
            <RotateCcw className='size-4' /> 恢复默认排序
          </button>
          <button onClick={openCreate}
            className='bg-primary hover:bg-primary/90 inline-flex h-9 items-center justify-center gap-2 rounded-lg px-4 text-sm font-medium text-white transition-colors'>
            <Plus className='size-4' /> 添加模型
          </button>
        </div>
      </div>

      {orderError && (
        <div className='bg-destructive/10 text-destructive rounded-lg px-4 py-3 text-sm'>
          {orderError}
        </div>
      )}

      <div className='console-table-card border-border/60 flex min-h-0 flex-1 flex-col overflow-hidden rounded-xl border'>
        <div className='min-h-0 flex-1 overflow-auto'>
          <table className='w-full text-sm'>
            <thead className='bg-muted sticky top-0 z-10'>
              <tr className='bg-muted/30 border-border/40 border-b'>
                <th className='text-muted-foreground px-4 py-3 text-left text-xs font-semibold tracking-wider uppercase'>ID</th>
                <th className='text-muted-foreground px-2 py-3 text-left text-xs font-semibold tracking-wider uppercase'>排序</th>
                <th className='text-muted-foreground px-4 py-3 text-left text-xs font-semibold tracking-wider uppercase'>模型开发者</th>
                <th className='text-muted-foreground px-4 py-3 text-left text-xs font-semibold tracking-wider uppercase'>模型ID</th>
                <th className='text-muted-foreground px-4 py-3 text-left text-xs font-semibold tracking-wider uppercase'>类型</th>
                <th className='text-muted-foreground px-4 py-3 text-left text-xs font-semibold tracking-wider uppercase'>标签</th>
                <th className='text-muted-foreground px-4 py-3 text-left text-xs font-semibold tracking-wider uppercase'>描述</th>
                <th className='text-muted-foreground px-4 py-3 text-left text-xs font-semibold tracking-wider uppercase'>状态</th>
                <th className='text-muted-foreground px-4 py-3 text-left text-xs font-semibold tracking-wider uppercase'>操作</th>
              </tr>
            </thead>
            <tbody className='divide-border/40 divide-y'>
              {loading ? (
                <tr><td colSpan={9} className='px-4 py-12 text-center'><Loader2 className='text-muted-foreground mx-auto size-6 animate-spin' /></td></tr>
              ) : models.length === 0 ? (
                <tr><td colSpan={9} className='px-4 py-12 text-center'><p className='text-muted-foreground text-sm'>暂无模型</p></td></tr>
              ) : models.map((m) => {
                const statusConf = STATUS_CONFIG[m.status] || STATUS_CONFIG[1]
                const tags = m.tags ? m.tags.split(',').map(t => t.trim()).filter(Boolean) : []
                return (
                  <tr
                    key={m.id}
                    onDragOver={(e) => {
                      const draggingId = dragIdRef.current
                      if (draggingId == null || draggingId === m.id) return
                      e.preventDefault()
                      e.dataTransfer.dropEffect = 'move'
                      if (overId !== m.id) setOverId(m.id)
                    }}
                    onDrop={(e) => {
                      e.preventDefault()
                      const droppedId = Number(e.dataTransfer.getData('text/plain')) || dragIdRef.current
                      if (droppedId) moveModelTo(droppedId, m.id)
                      dragIdRef.current = null
                      setOverId(null)
                    }}
                    className={cn(
                      'hover:bg-muted/20 transition-colors',
                      m.status === 2 && 'opacity-50',
                      overId === m.id && 'bg-primary/5 ring-primary/40 ring-1 ring-inset',
                    )}
                  >
                    <td className='px-4 py-3'><span className='text-muted-foreground font-mono text-xs'>{m.id}</span></td>
                    <td className='px-2 py-3'>
                      <button
                        type='button'
                        draggable={!orderSaving}
                        aria-label={`拖动调整 ${m.name} 的顺序`}
                        title='拖动排序；聚焦后可用 ↑/↓ 移动'
                        onDragStart={(e) => {
                          dragIdRef.current = m.id
                          e.dataTransfer.effectAllowed = 'move'
                          e.dataTransfer.setData('text/plain', String(m.id))
                          setOverId(null)
                        }}
                        onDragEnd={() => {
                          dragIdRef.current = null
                          setOverId(null)
                        }}
                        onKeyDown={(e) => {
                          if (e.key === 'ArrowUp') {
                            e.preventDefault()
                            moveModelByOffset(m.id, -1)
                          } else if (e.key === 'ArrowDown') {
                            e.preventDefault()
                            moveModelByOffset(m.id, 1)
                          }
                        }}
                        className={cn(
                          'text-muted-foreground hover:text-foreground focus-visible:ring-ring inline-flex cursor-grab items-center justify-center rounded-md p-1.5 active:cursor-grabbing focus-visible:ring-2 focus-visible:outline-none',
                          orderSaving && 'pointer-events-none opacity-40',
                        )}
                      >
                        <GripVertical className='size-4' />
                      </button>
                    </td>
                    <td className='px-4 py-3'><span className='text-sm'>{m.owner}</span></td>
                    <td className='px-4 py-3'><span className='font-medium'>{m.name}</span></td>
                    <td className='px-4 py-3'>
                      <span className='bg-muted/60 text-muted-foreground rounded-md px-2 py-0.5 text-xs font-medium'>
                        {modelTypeLabel(m.type)}
                      </span>
                    </td>
                    <td className='px-4 py-3'>
                      <div className='flex flex-wrap gap-1'>
                        {tags.slice(0, 2).map((tag) => (
                          <span key={tag} className='bg-muted/50 rounded px-1.5 py-0.5 text-[11px]'>{tag}</span>
                        ))}
                        {tags.length > 2 && (
                          <span className='text-muted-foreground text-[11px]'>+{tags.length - 2}</span>
                        )}
                      </div>
                    </td>
                    <td className='px-4 py-3'>
                      <span className='text-muted-foreground text-sm'>{m.description || '-'}</span>
                    </td>
                    <td className='px-4 py-3'>
                      <span className={cn('inline-flex items-center gap-1.5 rounded-md px-2 py-0.5 text-xs font-medium', statusConf.className)}>
                        <span className={cn('size-1.5 rounded-full', m.status === 1 ? 'bg-emerald-500' : 'bg-red-500')} />
                        {statusConf.label}
                      </span>
                    </td>
                    <td className='px-4 py-3'>
                      <div className='flex items-center gap-1'>
                        <button onClick={() => openEdit(m)} className='hover:bg-muted inline-flex items-center gap-1 rounded-lg px-2 py-1.5 text-xs font-medium transition-colors'>
                          <Pencil className='size-3.5' /> 编辑
                        </button>
                        {m.type !== 'asr' && (
                          <button
                            onClick={() => {
                              if (m.type === 'video') {
                                setVideoCreditRow(m)
                                setVideoCreditOpen(true)
                              } else if (m.type === 'tts') {
                                setAudioCreditRow(m)
                                setAudioCreditOpen(true)
                              } else {
                                setCreditRow(m)
                                setCreditOpen(true)
                              }
                            }}
                            className='hover:bg-amber-500/10 text-amber-600 dark:text-amber-400 inline-flex items-center gap-1 rounded-lg px-2 py-1.5 text-xs font-medium transition-colors'>
                            <Coins className='size-3.5' /> 积分
                          </button>
                        )}
                        <button onClick={() => { setEndpointRow(m); setEndpointOpen(true) }} className='hover:bg-blue-500/10 text-blue-600 dark:text-blue-400 inline-flex items-center gap-1 rounded-lg px-2 py-1.5 text-xs font-medium transition-colors'>
                          <Link2 className='size-3.5' /> 端点
                        </button>
                        {(m.type === 'image' || m.type === 'video' || m.type === 'tts') && (
                          <button onClick={() => openParam(m)}
                            className={cn('inline-flex items-center gap-1 rounded-lg px-2 py-1.5 text-xs font-medium transition-colors',
                              m.param_spec_valid === false
                                ? 'hover:bg-amber-500/10 text-amber-600 dark:text-amber-400'
                                : 'hover:bg-muted')}>
                            <Settings2 className='size-3.5' /> 参数
                          </button>
                        )}
                        <button onClick={() => handleToggle(m)}
                          className={cn('inline-flex items-center gap-1 rounded-lg px-2 py-1.5 text-xs font-medium transition-colors',
                            m.status === 1 ? 'hover:bg-amber-500/10 text-amber-600 dark:text-amber-400' : 'hover:bg-emerald-500/10 text-emerald-600 dark:text-emerald-400')}>
                          {m.status === 1 ? <><PowerOff className='size-3.5' /> 禁用</> : <><Power className='size-3.5' /> 启用</>}
                        </button>
                        <button onClick={() => { setDeleteRow(m); setDeleteOpen(true) }}
                          className='text-destructive hover:bg-destructive/10 inline-flex items-center gap-1 rounded-lg px-2 py-1.5 text-xs font-medium transition-colors'>
                          <Trash2 className='size-3.5' /> 删除
                        </button>
                      </div>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      </div>

      {/* 新增/编辑弹框 */}
      {drawerOpen && (
        <div className='fixed inset-0 z-[100] flex items-center justify-center'>
          <div className='console-modal-overlay bg-background/80 fixed inset-0 backdrop-blur-sm' onClick={() => setDrawerOpen(false)} />
          <div className='console-modal-card bg-background border-border/60 relative z-10 w-full max-w-lg rounded-xl border shadow-lg'>
            <div className='flex items-center justify-between border-b border-border/40 px-6 py-4'>
              <h2 className='text-lg font-semibold'>{editRow ? '编辑模型' : '添加模型'}</h2>
              <button onClick={() => setDrawerOpen(false)} className='hover:bg-muted rounded-lg p-1.5 transition-colors'><X className='size-4' /></button>
            </div>
            <div className='p-6 space-y-4'>
              {formError && <div className='bg-destructive/10 text-destructive rounded-lg px-4 py-3 text-sm'>{formError}</div>}

              <div className='space-y-2'>
                <label className='text-sm font-medium'>模型开发者</label>
                <input type='text' value={formOwner} onChange={(e) => setFormOwner(e.target.value)} placeholder='例如: OpenAI'
                  className='border-border/60 bg-background focus-visible:ring-ring flex h-9 w-full rounded-lg border px-3 text-sm focus-visible:ring-2 focus-visible:outline-none' />
              </div>

              <div className='space-y-2'>
                <label className='text-sm font-medium'>模型ID</label>
                <input type='text' value={formName} onChange={(e) => setFormName(e.target.value)} placeholder='例如: gpt-4o'
                  className='border-border/60 bg-background focus-visible:ring-ring flex h-9 w-full rounded-lg border px-3 text-sm focus-visible:ring-2 focus-visible:outline-none' />
              </div>

              <div className='space-y-2'>
                <label className='text-sm font-medium'>类型</label>
                <select
                  value={formType}
                  onChange={(e) => setFormType(e.target.value)}
                  className='border-border/60 bg-background focus-visible:ring-ring flex h-9 w-full rounded-lg border px-3 text-sm focus-visible:ring-2 focus-visible:outline-none'
                >
                  {MODEL_TYPE_OPTIONS.map((t) => (
                    <option key={t.value} value={t.value}>{t.label}</option>
                  ))}
                </select>
                <p className='text-muted-foreground text-xs'>
                  决定参考图附加计费是否生效：「图像生成」类型的模型才会按参考图张数加价
                </p>
              </div>

              <div className='space-y-2'>
                <label className='text-sm font-medium'>标签 <span className='text-muted-foreground font-normal'>（可选）</span></label>
                <input type='text' value={formTags} onChange={(e) => setFormTags(e.target.value)} placeholder='多个标签用逗号分隔，如: 对话,代码'
                  className='border-border/60 bg-background focus-visible:ring-ring flex h-9 w-full rounded-lg border px-3 text-sm focus-visible:ring-2 focus-visible:outline-none' />
                <p className='text-muted-foreground text-xs'>用于模型广场的筛选和展示</p>
              </div>

              <div className='space-y-2'>
                <label className='text-sm font-medium'>描述</label>
                <input type='text' value={formDesc} onChange={(e) => setFormDesc(e.target.value)} placeholder='可选'
                  className='border-border/60 bg-background focus-visible:ring-ring flex h-9 w-full rounded-lg border px-3 text-sm focus-visible:ring-2 focus-visible:outline-none' />
              </div>

            </div>
            <div className='flex justify-end gap-3 border-t border-border/40 px-6 py-4'>
              <button onClick={() => setDrawerOpen(false)} disabled={formSaving}
                className='border-border/60 hover:bg-muted inline-flex h-9 items-center justify-center rounded-lg border px-4 text-sm font-medium transition-colors'>取消</button>
              <button onClick={handleSave} disabled={formSaving}
                className='bg-primary hover:bg-primary/90 inline-flex h-9 items-center justify-center gap-2 rounded-lg px-4 text-sm font-medium text-white transition-colors disabled:opacity-50'>
                {formSaving && <Loader2 className='size-4 animate-spin' />}
                {formSaving ? '保存中...' : '保存'}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* 参数配置 */}
      {paramOpen && paramRow && (
        <div className='fixed inset-0 z-[100] flex items-center justify-center'>
          <div className='console-modal-overlay bg-background/80 fixed inset-0 backdrop-blur-sm' onClick={() => setParamOpen(false)} />
          <div className='console-modal-card bg-background border-border/60 relative z-10 flex max-h-[90vh] w-full max-w-3xl flex-col rounded-xl border shadow-lg'>
            <div className='flex items-center justify-between border-b border-border/40 px-6 py-4'>
              <div>
                <h2 className='text-lg font-semibold'>参数配置</h2>
                <p className='text-muted-foreground mt-1 text-xs'>{paramRow.name}</p>
              </div>
              <button onClick={() => setParamOpen(false)} className='hover:bg-muted rounded-lg p-1.5 transition-colors'><X className='size-4' /></button>
            </div>
            <div className='min-h-0 flex-1 space-y-3 overflow-auto p-6'>
              {paramError && <div className='bg-destructive/10 text-destructive rounded-lg px-4 py-3 text-sm'>{paramError}</div>}
              <p className='text-muted-foreground text-xs'>
                保存前服务端会校验 JSON 结构。图像模型支持 textarea、segmented、ratio_size、pixel_size、ref_images；视频模型支持 textarea、segmented、number、ref_images、ref_audios、ref_videos。
              </p>
              <textarea
                value={paramText}
                onChange={(e) => setParamText(e.target.value)}
                spellCheck={false}
                className='border-border/60 bg-background focus-visible:ring-ring min-h-[420px] w-full rounded-lg border p-3 font-mono text-xs leading-5 focus-visible:ring-2 focus-visible:outline-none'
              />
            </div>
            <div className='flex flex-wrap items-center justify-end gap-3 border-t border-border/40 px-6 py-4'>
              <button onClick={() => setParamOpen(false)} disabled={paramSaving}
                className='border-border/60 hover:bg-muted inline-flex h-9 items-center justify-center rounded-lg border px-4 text-sm font-medium transition-colors'>取消</button>
              <button onClick={formatParam} disabled={paramSaving}
                className='border-border/60 hover:bg-muted inline-flex h-9 items-center justify-center rounded-lg border px-4 text-sm font-medium transition-colors'>格式化</button>
              <button onClick={handleClearParam} disabled={paramSaving}
                className='text-destructive hover:bg-destructive/10 inline-flex h-9 items-center justify-center rounded-lg px-4 text-sm font-medium transition-colors'>清除</button>
              <button onClick={handleSaveParam} disabled={paramSaving}
                className='bg-primary hover:bg-primary/90 inline-flex h-9 items-center justify-center gap-2 rounded-lg px-4 text-sm font-medium text-white transition-colors disabled:opacity-50'>
                {paramSaving && <Loader2 className='size-4 animate-spin' />}
                {paramSaving ? '保存中...' : '保存'}
              </button>
            </div>
          </div>
        </div>
      )}

      <ConfirmDialog open={deleteOpen} onOpenChange={setDeleteOpen} title='确认删除'
        description={<>确定要删除模型 <span className='text-foreground font-semibold'>{deleteRow?.name}</span> 吗？</>}
        confirmText='删除' destructive loading={actionLoading} onConfirm={handleDeleteConfirm} />

      {creditRow && (
        <CreditRuleManager
          open={creditOpen}
          onOpenChange={setCreditOpen}
          modelId={creditRow.id}
          modelName={creditRow.name}
        />
      )}

      {videoCreditRow && (
        <VideoCreditRuleManager
          open={videoCreditOpen}
          onOpenChange={setVideoCreditOpen}
          modelId={videoCreditRow.id}
          modelName={videoCreditRow.name}
        />
      )}

      {audioCreditRow && (
        <AudioCreditRuleManager
          open={audioCreditOpen}
          onOpenChange={setAudioCreditOpen}
          modelId={audioCreditRow.id}
          modelName={audioCreditRow.name}
        />
      )}

      {endpointRow && (
        <ModelEndpointManager
          open={endpointOpen}
          onOpenChange={setEndpointOpen}
          modelId={endpointRow.id}
          modelName={endpointRow.name}
        />
      )}
    </div>
  )
}
