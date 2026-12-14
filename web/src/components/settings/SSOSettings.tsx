import { Copy } from 'lucide-react'
import { type FormEvent, useEffect, useState } from 'react'
import SettingsCard from '@/components/settings/SettingsCard'
import { CheckMark } from '@/components/ui/Checkbox'
import Field from '@/components/ui/Field'
import { Button } from '@/components/ui/Modal'
import { deleteSSO, getSSO, saveSSO, type SSOSettings as Settings } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import { askConfirm } from '@/lib/dialog'
import { t } from '@/i18n'

// SSOSettings 是系统设置里的「单点登录」（管理员）：用 YesNAS 的账号登录万象。
// 在 YesNAS「系统 → 用户 → 单点登录」里添加应用，回调地址填这里显示的；YesNAS 给的发行者地址、客户端 ID、密钥填到这里。
// 密钥保存后不再显示，留空是不改。「自动登录」开着时，没登录的人打开万象直接跳去 YesNAS（见 AuthGate）
export default function SSOSettings() {
  const [cur, setCur] = useState<Settings | null>(null)
  const [form, setForm] = useState({ issuer: '', client_id: '', client_secret: '', auto: true })
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState(false)

  const fill = (s: Settings) => {
    setCur(s)
    setForm({ issuer: s.issuer, client_id: s.client_id, client_secret: '', auto: s.enabled ? s.auto : true })
  }
  useEffect(() => {
    getSSO()
      .then(fill)
      .catch((e: Error) => setError(e.message))
  }, [])

  const save = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError('')
    setSaved(false)
    try {
      fill(await saveSSO(form))
      setSaved(true)
    } catch (err) {
      setError((err as Error).message)
    }
    setBusy(false)
  }
  const turnOff = async () => {
    if (
      !(await askConfirm(t('关闭单点登录？'), {
        message: t(
          '大家要用万象自己的名字和密码登录。用 NAS 账号新建的成员没有万象密码，需要管理员在「成员」里给他们设一个。',
        ),
        confirmLabel: t('关闭'),
      }))
    )
      return
    try {
      await deleteSSO()
      fill(await getSSO())
      setSaved(false)
    } catch (err) {
      setError((err as Error).message)
    }
  }

  return (
    <form onSubmit={save}>
      <SettingsCard
        id="sso"
        title={t('单点登录')}
        description={t(
          '用 NAS（例如 YesNAS）的账号登录万象，不用再输密码。第一次登录时自动建账号；万象里已经有同名账号的，要输一次它的万象密码确认。',
        )}
        footer={
          error ? (
            <span className="text-danger">{error}</span>
          ) : saved ? (
            t('已保存')
          ) : cur?.enabled ? (
            t('已开启')
          ) : (
            t('没有开启')
          )
        }
        footerActions={
          <>
            {cur?.enabled && <Button onClick={turnOff}>{t('关闭单点登录')}</Button>}
            <Button primary type="submit" disabled={busy || !cur}>
              {busy ? t('正在保存…') : t('保存')}
            </Button>
          </>
        }
      >
        <div className="space-y-5">
          <div>
            <div className="mb-1.5 text-body font-medium">{t('回调地址')}</div>
            <div className="flex items-center gap-2">
              <code className="min-w-0 flex-1 truncate rounded-lg border border-line bg-fg/[0.03] px-3 py-2 font-mono text-caption">
                {cur?.callback ?? '…'}
              </code>
              <Button onClick={() => cur && void copyText(cur.callback)}>
                <Copy className="size-4" />
                {t('复制')}
              </Button>
            </div>
            <p className="mt-1.5 text-caption text-muted">
              {t('在 NAS 的单点登录设置里添加应用时填这个。用别的地址（域名、IP）打开万象时，那个地址也要加上。')}
            </p>
          </div>
          <Field
            label={t('发行者地址')}
            value={form.issuer}
            onChange={(e) => setForm({ ...form, issuer: e.target.value })}
            placeholder="http://192.168.1.10:8080"
            autoComplete="off"
            spellCheck={false}
            className="font-mono"
          />
          <Field
            label={t('客户端 ID')}
            value={form.client_id}
            onChange={(e) => setForm({ ...form, client_id: e.target.value })}
            autoComplete="off"
            spellCheck={false}
            className="font-mono"
          />
          <Field
            label={t('客户端密钥')}
            type="password"
            value={form.client_secret}
            onChange={(e) => setForm({ ...form, client_secret: e.target.value })}
            placeholder={cur?.has_secret ? t('已保存，不改就留空') : ''}
            autoComplete="new-password"
          />
          <label className="flex cursor-pointer items-start gap-3">
            <input
              type="checkbox"
              className="sr-only"
              checked={form.auto}
              onChange={(e) => setForm({ ...form, auto: e.target.checked })}
            />
            <CheckMark checked={form.auto} className="mt-0.5" />
            <span>
              <span className="block text-body font-medium">{t('自动登录')}</span>
              <span className="block text-caption text-muted">
                {t('没登录时打开万象直接跳去 NAS 登录；在 NAS 里已经登录着就不用再登录。退出登录后可以改用密码登录。')}
              </span>
            </span>
          </label>
        </div>
      </SettingsCard>
    </form>
  )
}
