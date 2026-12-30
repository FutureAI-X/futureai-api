import { useEffect, useState } from 'react'
import { Coins, Loader2, X } from 'lucide-react'
import {
  getAudioCreditRule,
  saveAudioCreditRule,
  type AudioCreditRule,
} from '../../api/admin-model'
import { CreditAmountInput } from './CreditAmountInput'
import { formatCredits, validCreditInput } from '../../lib/credits'

interface AudioCreditRuleManagerProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  modelId: number
  modelName: string
}

/** 把输入解析成积分；空串按 0 处理，格式不合法返回 null。 */
function parseCredit(raw: string): number | null {
  const text = raw.trim()
  if (text === '') return 0
  if (!validCreditInput(text)) return null
  const value = Number(text)
  return Number.isFinite(value) ? value : null
}

export function AudioCreditRuleManager({ open, onOpenChange, modelId, modelName }: AudioCreditRuleManagerProps) {
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  const [description, setDescription] = useState('')
  const [status, setStatus] = useState(1)
  const [billingMode, setBillingMode] = useState('per_character')
  const [creditsPer10KChars, setCreditsPer10KChars] = useState('0')

  useEffect(() => {
    if (!open) return
    let cancelled = false
    setLoading(true)
    setError('')

    getAudioCreditRule(modelId)
      .then((res) => {
        if (cancelled) return
        if (!res.success) {
          setError('获取音频计费规则失败')
          return
        }
        const rule: AudioCreditRule | null = res.data
        if (!rule) {
          setDescription('')
          setStatus(1)
          setBillingMode('per_character')
          setCreditsPer10KChars('0')
          return
        }
        setDescription(rule.description ?? '')
        setStatus(rule.status ?? 1)
        setBillingMode(rule.billing_mode || 'per_character')
        setCreditsPer10KChars(formatCredits(rule.credits_per_10k_chars ?? 0))
      })
      .catch(() => {
        if (!cancelled) setError('获取音频计费规则失败')
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })

    return () => {
      cancelled = true
    }
  }, [open, modelId])

  async function handleSave() {
    setError('')
    const per10K = parseCredit(creditsPer10KChars)
    if (per10K === null) {
      setError('积分/万字符格式不正确，最多 3 位小数')
      return
    }
    if (description.trim().length > 255) {
      setError('说明不能超过 255 个字符')
      return
    }

    setSaving(true)
    try {
      const res = await saveAudioCreditRule(modelId, {
        description: description.trim(),
        status,
        billing_mode: billingMode,
        credits_per_10k_chars: per10K,
      })
      if (!res.success) {
        setError(res.message || '保存失败')
        return
      }
      onOpenChange(false)
    } catch {
      setError('保存失败')
    } finally {
      setSaving(false)
    }
  }

  if (!open) return null

  return (
    <div className='fixed inset-0 z-[100] flex items-center justify-center p-4'>
      <div className='console-modal-overlay bg-background/80 fixed inset-0 backdrop-blur-sm' onClick={() => onOpenChange(false)} />
      <div className='console-modal-card bg-background border-border/60 relative z-10 flex max-h-[85vh] w-full max-w-2xl flex-col rounded-xl border shadow-lg'>
        <div className='flex items-center justify-between border-b border-border/40 px-6 py-4'>
          <div className='flex items-center gap-3'>
            <Coins className='size-5 text-amber-500' />
            <div>
              <h2 className='text-lg font-semibold'>音频计费规则</h2>
              <p className='text-muted-foreground text-sm'>
                配置模型 <span className='text-foreground font-medium'>{modelName}</span> 的语音合成计费
              </p>
            </div>
          </div>
          <button onClick={() => onOpenChange(false)} className='hover:bg-muted rounded-lg p-1.5 transition-colors'>
            <X className='size-4' />
          </button>
        </div>

        <div className='flex-1 overflow-auto p-6'>
          {loading ? (
            <div className='flex h-40 items-center justify-center'>
              <Loader2 className='text-muted-foreground size-6 animate-spin' />
            </div>
          ) : (
            <div className='space-y-5'>
              {error && <div className='bg-destructive/10 text-destructive rounded-lg px-4 py-3 text-sm'>{error}</div>}

              <div className='border-border/60 rounded-lg border p-5'>
                <h3 className='mb-3 text-sm font-medium'>计费模式</h3>
                <select
                  value={billingMode}
                  onChange={(e) => setBillingMode(e.target.value)}
                  className='border-border/60 bg-background focus-visible:ring-ring flex h-9 w-full rounded-lg border px-3 text-sm focus-visible:ring-2 focus-visible:outline-none'
                >
                  <option value='per_character'>按字符计费</option>
                </select>
                <p className='text-muted-foreground mt-2 text-xs leading-relaxed'>
                  计费字符按模型参数规格里的 count_mode 统计。DeepSeek 语音合成使用 cjk_weighted：汉字算 2，其他字符算 1。
                </p>
              </div>

              <div className='border-border/60 rounded-lg border p-5'>
                <h3 className='mb-3 text-sm font-medium'>按字符计费</h3>
                <div className='space-y-2'>
                  <label className='text-sm font-medium'>积分 / 万字符</label>
                  <CreditAmountInput value={creditsPer10KChars} onChange={setCreditsPer10KChars} />
                </div>
                <p className='text-muted-foreground mt-3 text-xs leading-relaxed'>
                  总积分 = 计费字符 ÷ 10000 × 积分/万字符。填 0 表示免费。
                </p>
              </div>

              <div className='border-border/60 rounded-lg border p-5'>
                <h3 className='mb-3 text-sm font-medium'>状态与说明</h3>
                <div className='grid grid-cols-1 gap-4 sm:grid-cols-2'>
                  <div className='space-y-2'>
                    <label className='text-sm font-medium'>状态</label>
                    <select
                      value={status}
                      onChange={(e) => setStatus(Number(e.target.value))}
                      className='border-border/60 bg-background focus-visible:ring-ring flex h-9 w-full rounded-lg border px-3 text-sm focus-visible:ring-2 focus-visible:outline-none'
                    >
                      <option value={1}>启用</option>
                      <option value={2}>禁用</option>
                    </select>
                  </div>
                  <div className='space-y-2'>
                    <label className='text-sm font-medium'>说明</label>
                    <input
                      type='text'
                      value={description}
                      maxLength={255}
                      onChange={(e) => setDescription(e.target.value)}
                      placeholder='展示给用户的可选说明'
                      className='border-border/60 bg-background focus-visible:ring-ring flex h-9 w-full rounded-lg border px-3 text-sm focus-visible:ring-2 focus-visible:outline-none'
                    />
                  </div>
                </div>
              </div>
            </div>
          )}
        </div>

        <div className='flex items-center justify-end gap-2 border-t border-border/40 px-6 py-4'>
          <button
            onClick={() => onOpenChange(false)}
            className='hover:bg-muted inline-flex h-9 items-center justify-center rounded-lg px-4 text-sm font-medium transition-colors'
          >
            取消
          </button>
          <button
            onClick={handleSave}
            disabled={saving || loading}
            className='bg-primary hover:bg-primary/90 inline-flex h-9 items-center justify-center gap-2 rounded-lg px-4 text-sm font-medium text-white transition-colors disabled:opacity-50'
          >
            {saving && <Loader2 className='size-4 animate-spin' />}
            {saving ? '保存中...' : '保存'}
          </button>
        </div>
      </div>
    </div>
  )
}
