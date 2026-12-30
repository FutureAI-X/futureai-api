import { useState, useEffect, useCallback } from 'react'
import {
  Plus,
  Trash2,
  Loader2,
  X,
  Coins,
  Settings,
  CheckCircle2,
  Image as ImageIcon,
} from 'lucide-react'
import {
  getCreditRule,
  saveCreditRule,
  deleteModelCreditRule,
  type CreditRule,
} from '../../api/admin-model'
import { ConfirmDialog } from './ConfirmDialog'
import { CREDIT_DECIMALS, formatCredits, hasMalformedCreditInput, validCreditInput } from '../../lib/credits'
import { CreditAmountInput } from './CreditAmountInput'

const RULE_TYPE_OPTIONS = [
  { value: 'per_request', label: '按次计费' },
  { value: 'per_token', label: '按 Token 计费' },
]

// 可参与参数组合计费的标准请求字段，与后端 supplier.CreditParamNames() 保持一致。
// 之外的名字永远匹配不上（计费只认标准字段），后端保存时也会拒绝。
const CREDIT_PARAM_NAMES = ['model', 'prompt', 'size', 'resolution', 'speed']

// 后端 model.DefaultTokenBillingConfig 的默认值，供管理端一键填入。
// H3 的供应商适配器会自己估算 token，这里通常只需要保留默认值；
// 想调预扣保守程度时，改 preauth_margin 即可。
const DEFAULT_TOKEN_CONFIG = {
  output_pixels_per_token: 1024,
  resolution_pixels: { '1K': 1048576, '2K': 4194304, '4K': 16777216 },
  text_chars_per_token: 1,
  text_token_overhead: 200,
  text_enhancement_multiplier: 3,
  ref_image_tokens: 6000,
  preauth_margin: 1.2,
}

// 表单项接口（credits 用字符串处理输入）
interface FormCreditCondition {
  param_path: string
  param_value: string
}

interface FormCreditItem {
  credits: string
  conditions: FormCreditCondition[]
}

interface CreditRuleManagerProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  modelId: number
  modelName: string
}

export function CreditRuleManager({ open, onOpenChange, modelId, modelName }: CreditRuleManagerProps) {
  const [rule, setRule] = useState<CreditRule | null>(null)
  const [loading, setLoading] = useState(true)
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [actionLoading, setActionLoading] = useState(false)

  // 表单
  const [formRuleType, setFormRuleType] = useState('per_request')
  const [formBaseCredits, setFormBaseCredits] = useState('')
  const [formDesc, setFormDesc] = useState('')
  const [formRefImageCredits, setFormRefImageCredits] = useState('')
  // per_token 三段单价与预扣估算参数（JSON 文本）
  const [formInputTextCredits, setFormInputTextCredits] = useState('')
  const [formImageInputCredits, setFormImageInputCredits] = useState('')
  const [formImageOutputCredits, setFormImageOutputCredits] = useState('')
  const [formTokenConfig, setFormTokenConfig] = useState('')
  const [formItems, setFormItems] = useState<FormCreditItem[]>([])
  const [formError, setFormError] = useState('')
  const [formSaving, setFormSaving] = useState(false)
  const [showSuccess, setShowSuccess] = useState(false)

  // 清空表单。所有「加载失败 / 无规则 / 删除成功」的分支都必须走这里，
  // 否则上一个模型的价格会串到下一个模型上。
  const resetForm = useCallback(() => {
    setRule(null)
    setFormRuleType('per_request')
    setFormBaseCredits('')
    setFormDesc('')
    setFormRefImageCredits('')
    setFormInputTextCredits('')
    setFormImageInputCredits('')
    setFormImageOutputCredits('')
    setFormTokenConfig('')
    setFormItems([])
  }, [])

  const loadRule = useCallback(async () => {
    setLoading(true)
    try {
      const res = await getCreditRule(modelId)
      if (res.success && res.data) {
        setRule(res.data)
        setFormRuleType(res.data.rule_type)
        setFormBaseCredits(formatCredits(res.data.base_credits))
        setFormDesc(res.data.description || '')
        // 老规则没有这个字段，用 ?? 兜底避免 formatCredits(undefined) 崩溃
        setFormRefImageCredits(formatCredits(res.data.ref_image_credits ?? 0))
        setFormInputTextCredits(formatCredits(res.data.input_text_credits_per_mtok ?? 0))
        setFormImageInputCredits(formatCredits(res.data.image_input_credits_per_mtok ?? 0))
        setFormImageOutputCredits(formatCredits(res.data.image_output_credits_per_mtok ?? 0))
        setFormTokenConfig(res.data.token_config
          ? JSON.stringify(res.data.token_config, null, 2)
          : '')
        // 将后端数据转换为表单格式
        setFormItems((res.data.items || []).map(item => ({
          credits: formatCredits(item.credits),
          conditions: (item.conditions || []).map(c => ({
            param_path: c.param_path,
            param_value: c.param_value,
          })),
        })))
      } else {
        resetForm()
      }
    } catch {
      resetForm()
    } finally {
      setLoading(false)
    }
  }, [modelId, resetForm])

  useEffect(() => {
    if (open) loadRule()
  }, [open, loadRule])

  // 有「填了但位数不对」的输入时禁用保存，与调整对话框一致：不等点击再报错。
  // 空值不算（基础积分必填、参考图积分留空表示不计费，两者都在提交时统一判断）。
  const hasMalformedInput = hasMalformedCreditInput(
    formRuleType === 'per_token'
      ? [formInputTextCredits, formImageInputCredits, formImageOutputCredits]
      : [formBaseCredits, formRefImageCredits, ...formItems.map((i) => i.credits)],
  )

  // 添加一个参数组合映射项（默认带一个空条件）
  const addItem = () => {
    setFormItems([...formItems, { credits: '', conditions: [{ param_path: '', param_value: '' }] }])
  }

  // 删除一个映射项
  const removeItem = (index: number) => {
    setFormItems(formItems.filter((_, i) => i !== index))
  }

  // 更新某个映射项的积分
  const updateItemCredits = (index: number, value: string) => {
    const newItems = [...formItems]
    newItems[index] = { ...newItems[index], credits: value }
    setFormItems(newItems)
  }

  // 给某个映射项添加一个条件
  const addCondition = (itemIndex: number) => {
    const newItems = [...formItems]
    newItems[itemIndex] = {
      ...newItems[itemIndex],
      conditions: [...newItems[itemIndex].conditions, { param_path: '', param_value: '' }],
    }
    setFormItems(newItems)
  }

  // 删除某个映射项的一个条件
  const removeCondition = (itemIndex: number, condIndex: number) => {
    const newItems = [...formItems]
    newItems[itemIndex] = {
      ...newItems[itemIndex],
      conditions: newItems[itemIndex].conditions.filter((_, i) => i !== condIndex),
    }
    setFormItems(newItems)
  }

  // 更新某个映射项的某个条件字段
  const updateCondition = (itemIndex: number, condIndex: number, field: keyof FormCreditCondition, value: string) => {
    const newItems = [...formItems]
    const conditions = [...newItems[itemIndex].conditions]
    conditions[condIndex] = { ...conditions[condIndex], [field]: value }
    newItems[itemIndex] = { ...newItems[itemIndex], conditions }
    setFormItems(newItems)
  }

  const handleSave = async () => {
    const perToken = formRuleType === 'per_token'

    // per_token 只按 token 计费，基础积分字段在界面上不展示，提交时固定为 0。
    let baseCredits = 0
    if (!perToken) {
      baseCredits = parseFloat(formBaseCredits)
      if (formBaseCredits.trim() === '' || isNaN(baseCredits) || baseCredits < 0) {
        setFormError('基础积分必须为 0 或正数')
        return
      }
      if (!validCreditInput(formBaseCredits)) {
        setFormError(`基础积分最多支持${CREDIT_DECIMALS}位小数`)
        return
      }
    }

    let refImageCredits = 0
    let inputTextCredits = 0
    let imageInputCredits = 0
    let imageOutputCredits = 0
    let tokenConfig: Record<string, unknown> | undefined
    let itemsPayload: Array<{ credits: number; conditions: Array<{ param_path: string; param_value: string }> }> | undefined

    const parsePrice = (raw: string, label: string): number | null => {
      const text = raw.trim() === '' ? '0' : raw.trim()
      if (!validCreditInput(text)) {
        setFormError(`${label}最多支持${CREDIT_DECIMALS}位小数`)
        return null
      }
      const value = parseFloat(text)
      if (isNaN(value) || value < 0) {
        setFormError(`${label}必须为 0 或正数`)
        return null
      }
      return value
    }

    if (perToken) {
      const textPrice = parsePrice(formInputTextCredits, '文本输入单价')
      if (textPrice === null) return
      const imageInPrice = parsePrice(formImageInputCredits, '图片输入单价')
      if (imageInPrice === null) return
      const imageOutPrice = parsePrice(formImageOutputCredits, '图片输出单价')
      if (imageOutPrice === null) return
      inputTextCredits = textPrice
      imageInputCredits = imageInPrice
      imageOutputCredits = imageOutPrice

      if (formTokenConfig.trim()) {
        try {
          tokenConfig = JSON.parse(formTokenConfig) as Record<string, unknown>
        } catch {
          setFormError('Token 估算参数必须是合法 JSON')
          return
        }
      }
    } else {
      // 参考图积分允许为 0（表示不计费），空值按 0 处理
      refImageCredits = formRefImageCredits.trim() === '' ? 0 : parseFloat(formRefImageCredits)
      if (isNaN(refImageCredits) || refImageCredits < 0) {
        setFormError('每张参考图积分不能为负数')
        return
      }
      if (!validCreditInput(formRefImageCredits.trim() === '' ? '0' : formRefImageCredits)) {
        setFormError(`每张参考图积分最多支持${CREDIT_DECIMALS}位小数`)
        return
      }

      // 验证参数组合映射
      for (let i = 0; i < formItems.length; i++) {
        const item = formItems[i]
        const credits = parseFloat(item.credits)
        if (isNaN(credits) || credits <= 0) {
          setFormError(`第 ${i + 1} 项的积分必须大于 0`)
          return
        }
        if (!validCreditInput(item.credits)) {
          setFormError(`第 ${i + 1} 项的积分最多支持${CREDIT_DECIMALS}位小数`)
          return
        }
        if (item.conditions.length === 0) {
          setFormError(`第 ${i + 1} 项至少需要 1 个参数条件`)
          return
        }
        for (let j = 0; j < item.conditions.length; j++) {
          const paramPath = item.conditions[j].param_path.trim()
          if (!paramPath || !item.conditions[j].param_value.trim()) {
            setFormError(`第 ${i + 1} 项的第 ${j + 1} 个条件参数路径和参数值不能为空`)
            return
          }
          // 提前拦一道，省一次往返；后端也会校验（前端可绕过）
          if (!CREDIT_PARAM_NAMES.includes(paramPath)) {
            setFormError(
              `第 ${i + 1} 项的第 ${j + 1} 个条件的参数路径「${paramPath}」不是标准请求字段，可选：${CREDIT_PARAM_NAMES.join('、')}`
            )
            return
          }
        }
      }
      itemsPayload = formItems.length > 0 ? formItems.map(item => ({
        credits: parseFloat(item.credits),
        conditions: item.conditions.map(c => ({
          param_path: c.param_path.trim(),
          param_value: c.param_value.trim(),
        })),
      })) : undefined
    }

    setFormSaving(true)
    setFormError('')
    try {
      const res = await saveCreditRule(modelId, {
        rule_type: formRuleType,
        base_credits: baseCredits,
        description: formDesc || undefined,
        ...(perToken ? {
          input_text_credits_per_mtok: inputTextCredits,
          image_input_credits_per_mtok: imageInputCredits,
          image_output_credits_per_mtok: imageOutputCredits,
          token_config: tokenConfig ?? {},
          ref_image_credits: 0,
        } : {
          ref_image_credits: refImageCredits,
          items: itemsPayload,
        }),
      })
      if (!res.success) {
        setFormError(res.message || '保存失败')
        return
      }
      setShowSuccess(true)
      setTimeout(() => setShowSuccess(false), 2000)
      loadRule()
    } catch {
      setFormError('网络错误')
    } finally {
      setFormSaving(false)
    }
  }

  const handleDeleteConfirm = async () => {
    if (!rule) return
    setActionLoading(true)
    try {
      await deleteModelCreditRule(modelId)
      setDeleteOpen(false)
      resetForm()
    } catch { /* ignore */ }
    finally { setActionLoading(false) }
  }

  if (!open) return null

  return (
    <div className='fixed inset-0 z-[100] flex items-center justify-center p-4'>
      <div className='console-modal-overlay bg-background/80 fixed inset-0 backdrop-blur-sm' onClick={() => onOpenChange(false)} />
      <div className='console-modal-card bg-background border-border/60 relative z-10 flex h-[85vh] w-full max-w-4xl flex-col rounded-xl border shadow-lg'>
        <div className='flex items-center justify-between border-b border-border/40 px-6 py-4'>
          <div className='flex items-center gap-3'>
            <Coins className='size-5 text-amber-500' />
            <div>
              <h2 className='text-lg font-semibold'>积分规则配置</h2>
              <p className='text-muted-foreground text-sm'>
                配置模型 <span className='font-medium text-foreground'>{modelName}</span> 的积分扣除规则
              </p>
            </div>
          </div>
          <button onClick={() => onOpenChange(false)} className='hover:bg-muted rounded-lg p-1.5 transition-colors'>
            <X className='size-4' />
          </button>
        </div>

        <div className='flex-1 overflow-auto p-6'>
          {loading ? (
            <div className='flex h-full items-center justify-center'>
              <Loader2 className='text-muted-foreground size-6 animate-spin' />
            </div>
          ) : (
            <div className='space-y-6'>
              {/* 基本规则配置 */}
              <div className='rounded-lg border border-border/60 p-5'>
                <div className='mb-5 flex items-center gap-2'>
                  <Settings className='size-4 text-muted-foreground' />
                  <h3 className='text-sm font-medium'>基本规则</h3>
                </div>

                <div className='grid grid-cols-2 gap-6'>
                  <div className='space-y-2'>
                    <label className='text-sm font-medium'>规则类型</label>
                    <select
                      value={formRuleType}
                      onChange={(e) => setFormRuleType(e.target.value)}
                      className='border-border/60 bg-background focus-visible:ring-ring flex h-9 w-full rounded-lg border px-3 text-sm focus-visible:ring-2 focus-visible:outline-none'
                    >
                      {RULE_TYPE_OPTIONS.map((t) => (
                        <option key={t.value} value={t.value}>{t.label}</option>
                      ))}
                    </select>
                    <p className='text-muted-foreground text-xs'>
                      {formRuleType === 'per_token'
                        ? '先按估算预扣，完成后按上游实际 token 多退少补'
                        : '每次请求按固定积分扣除'}
                    </p>
                  </div>

                  {formRuleType !== 'per_token' && (
                    <div className='space-y-2'>
                      <label className='text-sm font-medium'>基础积分</label>
                      <div className='flex items-start gap-2'>
                        <CreditAmountInput
                          value={formBaseCredits}
                          onChange={setFormBaseCredits}
                          placeholder='例如: 10'
                          className='flex-1'
                        />
                        <span className='text-muted-foreground pt-2 text-sm whitespace-nowrap'>积分/次</span>
                      </div>
                      <p className='text-muted-foreground text-xs'>每次 API 调用扣除的基础积分数量</p>
                    </div>
                  )}
                </div>

                <div className='mt-5 space-y-2'>
                  <label className='text-sm font-medium'>描述 <span className='text-muted-foreground font-normal'>（可选）</span></label>
                  <input
                    type='text'
                    value={formDesc}
                    onChange={(e) => setFormDesc(e.target.value)}
                    placeholder='规则说明'
                    className='border-border/60 bg-background focus-visible:ring-ring flex h-9 w-full rounded-lg border px-3 text-sm focus-visible:ring-2 focus-visible:outline-none'
                  />
                </div>
              </div>

              {/* Token 三段单价 */}
              {formRuleType === 'per_token' && (
                <div className='rounded-lg border border-border/60 p-5'>
                  <div className='mb-4 flex items-center gap-2'>
                    <Coins className='size-4 text-muted-foreground' />
                    <h3 className='text-sm font-medium'>Token 三段单价</h3>
                  </div>
                  <p className='text-muted-foreground mb-4 text-xs'>
                    单位为「积分 / 百万 token」。提交时按估算预扣，任务完成后按上游返回的实际
                    usage 结算，多退少补；参考图成本已包含在图片输入 token 中。
                  </p>

                  <div className='grid grid-cols-1 gap-4 md:grid-cols-3'>
                    <div className='space-y-2'>
                      <label className='text-sm font-medium'>文本输入</label>
                      <div className='flex items-start gap-2'>
                        <CreditAmountInput
                          value={formInputTextCredits}
                          onChange={setFormInputTextCredits}
                          placeholder='0'
                          className='flex-1'
                        />
                        <span className='text-muted-foreground pt-2 text-xs whitespace-nowrap'>积分/百万 tokens</span>
                      </div>
                    </div>
                    <div className='space-y-2'>
                      <label className='text-sm font-medium'>图片输入</label>
                      <div className='flex items-start gap-2'>
                        <CreditAmountInput
                          value={formImageInputCredits}
                          onChange={setFormImageInputCredits}
                          placeholder='0'
                          className='flex-1'
                        />
                        <span className='text-muted-foreground pt-2 text-xs whitespace-nowrap'>积分/百万 tokens</span>
                      </div>
                    </div>
                    <div className='space-y-2'>
                      <label className='text-sm font-medium'>图片输出</label>
                      <div className='flex items-start gap-2'>
                        <CreditAmountInput
                          value={formImageOutputCredits}
                          onChange={setFormImageOutputCredits}
                          placeholder='0'
                          className='flex-1'
                        />
                        <span className='text-muted-foreground pt-2 text-xs whitespace-nowrap'>积分/百万 tokens</span>
                      </div>
                    </div>
                  </div>

                  <div className='mt-5 space-y-2'>
                    <div className='flex items-center justify-between gap-3'>
                      <label className='text-sm font-medium'>
                        预扣估算参数 <span className='text-muted-foreground font-normal'>（JSON，可选）</span>
                      </label>
                      <button
                        type='button'
                        onClick={() => setFormTokenConfig(JSON.stringify(DEFAULT_TOKEN_CONFIG, null, 2))}
                        className='text-primary hover:bg-primary/10 inline-flex h-8 items-center gap-1 rounded-lg px-3 text-xs font-medium transition-colors'
                      >
                        填入默认值
                      </button>
                    </div>
                    <textarea
                      value={formTokenConfig}
                      onChange={(e) => setFormTokenConfig(e.target.value)}
                      rows={7}
                      placeholder='留空即使用默认值，通常不需要填写'
                      className='border-border/60 bg-background focus-visible:ring-ring flex w-full rounded-lg border px-3 py-2 font-mono text-xs focus-visible:ring-2 focus-visible:outline-none'
                    />
                    <div className='text-muted-foreground bg-muted/40 space-y-2 rounded-md px-3 py-2 text-xs leading-relaxed'>
                      <p>
                        <strong className='text-foreground font-medium'>留空即可。</strong>
                        MiniMax-H3-Image 的 token 由供应商适配器自行估算，这里通常不需要填写；
                        对 H3 只有 <code>preauth_margin</code> 会生效，想调整预扣保守程度时填{' '}
                        <code>{'{"preauth_margin": 1.2}'}</code> 即可。
                      </p>
                      <ul className='list-disc space-y-0.5 pl-5'>
                        <li><code>output_pixels_per_token</code>：多少像素折算 1 个输出 token，默认 1024。</li>
                        <li><code>resolution_pixels</code>：比例尺寸时各分辨率档位的目标面积；像素尺寸模型不需要。</li>
                        <li><code>text_chars_per_token</code>：文本字符到 token 的粗略系数，默认 1。</li>
                        <li><code>text_token_overhead</code>：每次请求固定文本 token 开销，默认 200。</li>
                        <li><code>text_enhancement_multiplier</code>：开启 Prompt 增强时的放大系数，默认 3。</li>
                        <li><code>ref_image_tokens</code>：每张参考图的保守 token 估算，默认 6000。</li>
                        <li><code>preauth_margin</code>：预扣安全系数，必须不小于 1，默认 1.2。</li>
                      </ul>
                    </div>
                  </div>
                </div>
              )}

              {formRuleType !== 'per_token' && (
                <>
              {/* 参数组合积分映射 */}
              <div className='rounded-lg border border-border/60 p-5'>
                <div className='mb-4 flex items-center justify-between'>
                  <div className='flex items-center gap-2'>
                    <Coins className='size-4 text-muted-foreground' />
                    <h3 className='text-sm font-medium'>参数组合积分映射 <span className='text-muted-foreground font-normal'>（可选）</span></h3>
                  </div>
                  <button
                    type='button'
                    onClick={addItem}
                    className='text-primary hover:bg-primary/10 inline-flex h-8 items-center gap-1 rounded-lg px-3 text-xs font-medium transition-colors'
                  >
                    <Plus className='size-3.5' /> 添加组合
                  </button>
                </div>

                <p className='text-muted-foreground mb-4 text-xs'>
                  为不同的参数组合设置差异化积分，当请求的所有条件都命中时使用该组合的积分，否则使用基础积分。
                  条件仅支持顶层参数且值必须为<strong className='font-medium text-foreground'>字符串</strong>，
                  数组类型的参数（如参考图）不会命中——参考图请用下方的「参考图附加计费」。
                </p>

                {formItems.length === 0 ? (
                  <div className='rounded-lg border border-dashed border-border/60 p-6 text-center'>
                    <p className='text-muted-foreground text-sm'>暂无参数组合映射</p>
                    <p className='text-muted-foreground text-xs mt-1'>点击上方按钮添加差异化计费规则</p>
                  </div>
                ) : (
                  <div className='space-y-4'>
                    {formItems.map((item, index) => (
                      <div key={index} className='rounded-lg border border-border/60 p-4'>
                        {/* 积分 */}
                        <div className='flex items-center gap-3'>
                          <div className='flex items-start gap-2'>
                            <label className='text-sm font-medium shrink-0 pt-2'>积分</label>
                            <CreditAmountInput
                              value={item.credits}
                              onChange={(v) => updateItemCredits(index, v)}
                              placeholder='例如: 0.01'
                              className='w-28'
                            />
                            <span className='text-muted-foreground pt-2 text-xs whitespace-nowrap'>积分/次</span>
                          </div>
                          <div className='ml-auto flex items-center gap-1'>
                            <button
                              type='button'
                              onClick={() => addCondition(index)}
                              className='text-primary hover:bg-primary/10 inline-flex h-8 items-center gap-1 rounded-lg px-3 text-xs font-medium transition-colors'
                            >
                              <Plus className='size-3.5' /> 添加条件
                            </button>
                            <button
                              type='button'
                              onClick={() => removeItem(index)}
                              className='hover:bg-destructive/10 text-destructive inline-flex h-9 w-9 items-center justify-center rounded-lg transition-colors'
                              title='删除此组合'
                            >
                              <Trash2 className='size-4' />
                            </button>
                          </div>
                        </div>

                        {/* 条件列表 */}
                        <div className='mt-3 space-y-2'>
                          <div className='grid grid-cols-[1fr_1fr_40px] gap-3 text-xs font-medium text-muted-foreground'>
                            <div>参数路径</div>
                            <div>参数值</div>
                            <div></div>
                          </div>                          {item.conditions.map((cond, condIndex) => (
                            <div key={condIndex} className='grid grid-cols-[1fr_1fr_40px] items-center gap-3'>
                              <input
                                type='text'
                                value={cond.param_path}
                                onChange={(e) => updateCondition(index, condIndex, 'param_path', e.target.value)}
                                placeholder={CREDIT_PARAM_NAMES.join(' / ')}
                                className='border-border/60 bg-background focus-visible:ring-ring flex h-9 w-full rounded-lg border px-3 text-sm focus-visible:ring-2 focus-visible:outline-none'
                              />
                              <input
                                type='text'
                                value={cond.param_value}
                                onChange={(e) => updateCondition(index, condIndex, 'param_value', e.target.value)}
                                placeholder='如: 1K'
                                className='border-border/60 bg-background focus-visible:ring-ring flex h-9 w-full rounded-lg border px-3 text-sm focus-visible:ring-2 focus-visible:outline-none'
                              />
                              <div className='flex justify-center'>
                                <button
                                  type='button'
                                  onClick={() => removeCondition(index, condIndex)}
                                  className='hover:bg-destructive/10 text-destructive inline-flex h-9 w-9 items-center justify-center rounded-lg transition-colors'
                                  title='删除条件'
                                >
                                  <Trash2 className='size-4' />
                                </button>
                              </div>
                            </div>
                          ))}
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </div>

              {/* 参考图附加计费 */}
              <div className='rounded-lg border border-border/60 p-5'>
                <div className='mb-4 flex items-center gap-2'>
                  <ImageIcon className='size-4 text-muted-foreground' />
                  <h3 className='text-sm font-medium'>参考图附加计费 <span className='text-muted-foreground font-normal'>（可选）</span></h3>
                </div>

                <p className='text-muted-foreground mb-4 text-xs'>
                  在基础积分之上<strong className='font-medium text-foreground'>叠加</strong>：图片生成时按请求中携带的参考图张数计费，
                  留空或填 0 表示不计费。参考图统一按标准字段 <code>image_urls</code> 数组计数，
                  数组里重复的 URL 只计一次。
                </p>

                {/* 这个依赖跨了两个界面（模型类型在「模型管理」里配），不写出来没人知道 */}
                <p className='text-muted-foreground mb-4 rounded-md bg-muted/40 px-3 py-2 text-xs'>
                  生效前提：该模型的<strong className='font-medium text-foreground'>类型必须是「图像生成」</strong>。
                  其它类型（文本/视频/音乐/其他）即使这里配了单价也不会加价——
                  如需修改，请到「模型管理」编辑该模型的类型。
                </p>

                <div className='space-y-2'>
                  <label className='text-sm font-medium'>每张参考图积分</label>
                  <div className='flex items-start gap-2'>
                    <CreditAmountInput
                      value={formRefImageCredits}
                      onChange={setFormRefImageCredits}
                      placeholder='0 表示不计费'
                      className='flex-1'
                    />
                    <span className='text-muted-foreground pt-2 text-sm whitespace-nowrap'>积分/张</span>
                  </div>
                  <p className='text-muted-foreground text-xs'>
                    例如基础积分 2.000、此处填 1.000，则带 3 张参考图共扣 5.000。
                    参考图按请求体的 <code>image_urls</code> 数组计数，同一张图只计一次
                  </p>
                </div>
              </div>
                </>
              )}

              {/* 错误提示 */}
              {formError && (
                <div className='bg-destructive/10 text-destructive rounded-lg px-4 py-3 text-sm'>{formError}</div>
              )}

              {/* 成功提示 */}
              {showSuccess && (
                <div className='bg-emerald-500/10 text-emerald-600 dark:text-emerald-400 flex items-center gap-2 rounded-lg px-4 py-3 text-sm'>
                  <CheckCircle2 className='size-4' />
                  积分规则保存成功
                </div>
              )}
            </div>
          )}
        </div>

        {/* 底部按钮 */}
        <div className='flex items-center justify-between border-t border-border/40 px-6 py-4'>
          <div>
            {rule && (
              <button
                onClick={() => setDeleteOpen(true)}
                className='text-destructive hover:bg-destructive/10 inline-flex h-9 items-center gap-1 rounded-lg px-4 text-sm font-medium transition-colors'
              >
                删除规则
              </button>
            )}
          </div>
          <div className='flex items-center gap-3'>
            <button
              onClick={() => onOpenChange(false)}
              disabled={formSaving}
              className='border-border/60 hover:bg-muted inline-flex h-9 items-center justify-center rounded-lg border px-4 text-sm font-medium transition-colors'
            >
              取消
            </button>
            <button
              onClick={handleSave}
              disabled={formSaving || hasMalformedInput}
              className='bg-primary hover:bg-primary/90 inline-flex h-9 items-center justify-center gap-2 rounded-lg px-4 text-sm font-medium text-white transition-colors disabled:opacity-50'
            >
              {formSaving && <Loader2 className='size-4 animate-spin' />}
              {formSaving ? '保存中...' : '保存'}
            </button>
          </div>
        </div>

        <ConfirmDialog
          open={deleteOpen}
          onOpenChange={setDeleteOpen}
          title='确认删除'
          description={<>确定要删除该模型的积分规则吗？</>}
          confirmText='删除'
          destructive
          loading={actionLoading}
          onConfirm={handleDeleteConfirm}
        />
      </div>
    </div>
  )
}
