import { Eye, EyeOff } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import Logo from '@/components/layout/Logo'
import SSOButton from '@/components/auth/SSOButton'
import TotpStep from '@/components/auth/TotpStep'
import { login, setupAdmin, ssoLink, type User } from '@/lib/api'
import { cx } from '@/lib/cx'
import { t, brandTracking } from '@/i18n'
import { tx } from '@/i18n/rich'
import { withBase } from '@/lib/base'

// LoginPage 是登录页，也是第一次打开时建管理员的页面（setup）。布局参考 Dribbble 的登录页：
// 左边一大块圆角的渐变画面（窄屏不显示），右边居中一个简洁的表单：大标题、带标签的输入框、黑色胶囊按钮
// 从 YesNAS 登录回来时地址上带的：sso_error 是没登录成功的原因；sso_link、sso_name 是万象里有同名成员，要输一次他的密码确认绑定。
// 读完就从地址栏上去掉，刷新页面不会再显示
function readSSOParams() {
  const q = new URLSearchParams(location.search)
  const out = { error: q.get('sso_error') ?? '', link: q.get('sso_link') ?? '', name: q.get('sso_name') ?? '' }
  if (out.error || out.link) {
    for (const k of ['sso_error', 'sso_link', 'sso_name']) q.delete(k)
    const rest = q.toString()
    history.replaceState(null, '', location.pathname + (rest ? `?${rest}` : '') + location.hash)
  }
  return out
}

export default function LoginPage({
  setup,
  sso,
  onSignedIn,
}: {
  setup: boolean
  sso?: boolean // 开着用 YesNAS 登录（单点登录）：表单上面多一个「用 NAS 账号登录」
  onSignedIn: (user: User) => void
}) {
  const [ssoParams] = useState(readSSOParams)
  const [name, setName] = useState('')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [show, setShow] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState(
    ssoParams.error ? t('用 NAS 账号登录没有成功：{reason}', { reason: ssoParams.error }) : '',
  )
  const [ticket, setTicket] = useState<string | null>(null) // 开着两步验证：密码对了以后的登录票，接着要验证码

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (setup && password !== confirm) {
      setError(t('两次输入的密码不一样'))
      return
    }
    setBusy(true)
    setError('')
    try {
      const res = setup ? await setupAdmin(name, password) : await login(name, password)
      if ('totp_required' in res) {
        setTicket(res.ticket)
        setBusy(false)
        return
      }
      onSignedIn(res.user)
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
      setBusy(false)
    }
  }

  return (
    <div className="flex min-h-screen bg-page">
      <ArtPanel />
      <main className="flex flex-1 items-center justify-center px-6 py-12">
        {ssoParams.link ? (
          <LinkStep ticket={ssoParams.link} name={ssoParams.name} />
        ) : ticket ? (
          <div className="w-full max-w-[380px]">
            <TotpStep
              ticket={ticket}
              onSignedIn={onSignedIn}
              onBack={() => {
                setTicket(null)
                setPassword('')
              }}
            />
          </div>
        ) : (
          <form onSubmit={submit} className="w-full max-w-[380px]">
            <div className="mb-10 flex items-center gap-2.5 lg:hidden">
              <Logo className="size-9" />
              <span className={cx('text-[18px] font-bold', brandTracking())}>{t('万象')}</span>
            </div>
            <h1 className="text-[28px] leading-tight font-bold tracking-tight">
              {setup ? t('欢迎使用万象') : t('登录万象')}
            </h1>
            <p className="mt-2 text-body text-muted">
              {setup
                ? t('先建一个管理员账号，之后可以在设置里给其他人加账号。')
                : t('用你的名字和密码登录，每个人各自一个账号。')}
            </p>

            {sso && !setup && <SSOButton className="mt-8" />}

            <div className={cx('space-y-5', !(sso && !setup) && 'mt-8')}>
              <Field label={t('名字')}>
                <input
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  autoFocus
                  autoComplete="username"
                  maxLength={20}
                  required
                  className={inputClass}
                />
              </Field>
              <Field label={t('密码')}>
                <div className="relative">
                  <input
                    type={show ? 'text' : 'password'}
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    autoComplete={setup ? 'new-password' : 'current-password'}
                    minLength={setup ? 8 : undefined}
                    required
                    className={cx(inputClass, 'pr-11')}
                  />
                  <button
                    type="button"
                    onClick={() => setShow((s) => !s)}
                    aria-label={show ? t('隐藏密码') : t('显示密码')}
                    className="absolute top-1/2 right-3 -translate-y-1/2 cursor-pointer text-muted hover:text-fg"
                  >
                    {show ? <EyeOff className="size-4.5" /> : <Eye className="size-4.5" />}
                  </button>
                </div>
              </Field>
              {setup && (
                <Field label={t('再输一次密码')}>
                  <input
                    type={show ? 'text' : 'password'}
                    value={confirm}
                    onChange={(e) => setConfirm(e.target.value)}
                    autoComplete="new-password"
                    minLength={8}
                    required
                    className={inputClass}
                  />
                </Field>
              )}
            </div>

            {error && <p className="mt-4 text-body text-danger">{error}</p>}

            <button
              type="submit"
              disabled={busy}
              className="mt-8 h-12 w-full cursor-pointer rounded-full bg-fg text-body font-semibold text-page transition hover:bg-fg/85 active:scale-[0.99] disabled:cursor-default disabled:opacity-60"
            >
              {busy ? (setup ? t('正在创建…') : t('正在登录…')) : setup ? t('创建并登录') : t('登录')}
            </button>

            <p className="mt-6 text-center text-caption text-muted">
              {setup
                ? t('密码至少 8 位。照片都存在你自己的服务器上。')
                : t('忘了密码？请管理员在「系统设置 → 成员」里帮你重置。')}
            </p>
          </form>
        )}
      </main>
    </div>
  )
}

// LinkStep：用 NAS 账号登录时，万象里已经有同名的成员（以前用密码登录的那个账号）。输一次他的万象密码确认是本人，
// 以后这个 NAS 账号就直接登进这个账号；不是本人的话，请管理员改名字
function LinkStep({ ticket, name }: { ticket: string; name: string }) {
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError('')
    try {
      const { next } = await ssoLink(ticket, password)
      location.assign(next || withBase('/')) // 整页重新加载，带着新的登录状态
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
      setBusy(false)
    }
  }
  return (
    <form onSubmit={submit} className="w-full max-w-[380px]">
      <h1 className="text-[28px] leading-tight font-bold tracking-tight">{t('确认是你的账号')}</h1>
      <p className="mt-2 text-body text-muted">
        {t('万象里已经有叫「{name}」的账号。输入它的万象密码，以后用 NAS 账号就能直接登录它。', { name })}
      </p>
      <div className="mt-8">
        <Field label={t('「{name}」的万象密码', { name })}>
          <input
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            autoFocus
            autoComplete="current-password"
            required
            className={inputClass}
          />
        </Field>
      </div>
      {error && <p className="mt-4 text-body text-danger">{error}</p>}
      <button
        type="submit"
        disabled={busy}
        className="mt-8 h-12 w-full cursor-pointer rounded-full bg-fg text-body font-semibold text-page transition hover:bg-fg/85 active:scale-[0.99] disabled:cursor-default disabled:opacity-60"
      >
        {busy ? t('正在登录…') : t('确认并登录')}
      </button>
      <p className="mt-6 text-center text-caption text-muted">
        {t('不是你的账号？请管理员在「系统设置 → 成员」里改一下名字，再用 NAS 账号登录。')}
      </p>
    </form>
  )
}

const inputClass =
  'h-12 w-full rounded-xl border border-line bg-surface px-4 text-body outline-none transition placeholder:text-muted focus:border-accent/60 focus:ring-4 focus:ring-accent/15'

function Field({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <label className="block">
      <span className="mb-2 block text-body font-semibold">{label}</span>
      {children}
    </label>
  )
}

// ArtPanel 是左边那一大块：几团大大的、模糊的彩色光斑慢慢飘，像 Dribbble 登录页左边的插画，
// 左上角标志，左下角一句话。没登录拿不到照片，所以用渐变画，不用照片
function ArtPanel() {
  return (
    <aside className="relative m-3 hidden w-[42%] max-w-[640px] shrink-0 overflow-hidden rounded-[28px] bg-[#2a1810] lg:block">
      <div className="art-blob absolute -top-24 -left-20 size-[420px] rounded-full bg-[#e8834f] opacity-80 blur-[90px]" />
      <div className="art-blob absolute top-1/3 -right-24 size-[380px] rounded-full bg-[#f2b263] opacity-60 blur-[90px] [animation-delay:-6s]" />
      <div className="art-blob absolute -bottom-28 left-1/4 size-[460px] rounded-full bg-[#b8462a] opacity-80 blur-[100px] [animation-delay:-12s]" />
      <div className="absolute inset-0 bg-[radial-gradient(circle_at_30%_20%,rgba(255,255,255,0.12),transparent_60%)]" />
      <div className="relative flex h-full flex-col justify-between p-10 text-white">
        <div className="flex items-center gap-2.5">
          <Logo className="size-9" />
          <span className={cx('text-[18px] font-bold', brandTracking())}>{t('万象')}</span>
        </div>
        <div>
          {/* 两行，每行不换行：窄一点的屏幕（左边这块也窄）字小一点，各种语言都放得下 */}
          <p className="text-[24px] leading-snug font-bold whitespace-nowrap xl:text-[30px]">
            {tx('拾起散落的时光碎片，{br}编织成岁月的诗篇。', { br: <br /> })}
          </p>
          <p className="mt-3 text-body text-white/70">{t('照片、视频都在你自己的服务器上，只有你允许的人能看。')}</p>
        </div>
      </div>
    </aside>
  )
}
