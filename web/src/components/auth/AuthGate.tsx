import { type ReactNode, useCallback, useEffect, useState } from 'react'
import { authState, logout, ssoStartURL, type User } from '@/lib/api'
import { GUEST, setCurrentUserId, UserContext } from '@/lib/session'
import { savedLocale, setLocale, t } from '@/i18n'
import LoginDialog from './LoginDialog'
import LoginPage from './LoginPage'
import { EMBEDDED, withBase } from '@/lib/base'

// AuthGate 包在整个应用外面：先问服务器还要不要建管理员、现在是谁登录着。
// 第一次打开（一个账号都没有）显示建管理员；没登录显示登录页；登录了才显示里面的应用。
// 访客模式开着时（设置里的「访客浏览」），没登录也显示应用，只能浏览；点「登录」弹出登录窗口（LoginDialog），
// 登录后重新加载当前页面，停在原来的地方。
// 任何请求回答 401（会话过期、在别处改了密码）都会回到登录页（访客模式开着时回到访客）
// 账号上存的语言和这个浏览器里的不一样时，用账号上的（换了会重新加载页面）
// 用 YesNAS 登录（单点登录）开着「自动登录」时：没登录就直接整页跳去 YesNAS，在那边登录着的话马上带着身份回来，
// 从 YesNAS 里点开万象就不用再登录。不自动跳的时候：刚从 YesNAS 回来出了错、要输密码确认绑定（地址上带着 sso_error、sso_link），
// 或者在这个标签页里刚退出登录（不然一退出又自动登上了，想换密码登录也不行）
const MANUAL = 'wanmory.sso.manual'
// 放在 YesNAS 里面时，人已经在 YesNAS 登录着了，总是自动走单点登录，不用再看到万象的登录页
function autoSSO(sso: { enabled: boolean; auto: boolean } | undefined) {
  if (!sso?.enabled || (!sso.auto && !EMBEDDED)) return false
  const q = new URLSearchParams(location.search)
  if (q.has('sso_error') || q.has('sso_link')) return false
  try {
    return sessionStorage.getItem(MANUAL) !== '1'
  } catch {
    return true
  }
}

function syncLocale(user: User | null) {
  if (user?.locale && user.locale !== savedLocale()) setLocale(user.locale as Parameters<typeof setLocale>[0])
}

export default function AuthGate({ children }: { children: ReactNode }) {
  const [state, setState] = useState<{
    setup: boolean
    user: User | null
    guest: boolean
    sso?: { enabled: boolean; auto: boolean }
  } | null>(null)
  const [signingIn, setSigningIn] = useState(false) // 访客点了「登录」：弹出登录窗口
  const [error, setError] = useState('')

  const load = useCallback(async () => {
    try {
      const s = await authState()
      if (!s.user && !s.setup_needed && autoSSO(s.sso)) {
        location.assign(ssoStartURL(location.pathname + location.search + location.hash))
        return // 页面马上换掉，什么都不画
      }
      if (s.user)
        try {
          sessionStorage.removeItem(MANUAL)
        } catch {
          /* 隐私模式下没有 sessionStorage */
        }
      setCurrentUserId(s.user?.id ?? null)
      syncLocale(s.user)
      setState({ setup: s.setup_needed, user: s.user, guest: s.guest, sso: s.sso })
      setError('')
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }, [])

  useEffect(() => {
    void load()
    const expired = () => {
      if (EMBEDDED) return void load() // YesNAS 换了人、重新登录了：用现在的人再单点登录一次
      setCurrentUserId(null)
      setState((s) => (s ? { ...s, user: null } : s))
    }
    window.addEventListener('wanmory-unauthorized', expired)
    return () => window.removeEventListener('wanmory-unauthorized', expired)
  }, [load])

  const signedIn = (user: User) => {
    setCurrentUserId(user.id)
    syncLocale(user)
    // 换了人，或者原来是访客：整页重新加载（地址不变，还停在原来的页面），上一个人、访客时的照片列表、缓存一点不留
    if ((state?.user && state.user.id !== user.id) || (!state?.user && state?.guest)) location.reload()
    else setState({ setup: false, user, guest: state?.guest ?? false })
  }
  const signOut = useCallback(async () => {
    await logout().catch(() => {})
    try {
      sessionStorage.setItem(MANUAL, '1') // 刚退出：这个标签页里不再自动用 YesNAS 登录
    } catch {
      /* 隐私模式下没有 sessionStorage */
    }
    location.assign(withBase('/')) // 整页重新加载，回到登录页，什么都不留
  }, [])

  if (error)
    return (
      <div className="flex min-h-screen items-center justify-center p-6 text-center text-body text-muted">
        {t('连不上服务器：')}
        {error}
      </div>
    )
  if (!state) return null
  if (!state.user && (!state.guest || new URLSearchParams(location.search).has('sso_link')))
    return <LoginPage setup={state.setup} sso={state.sso?.enabled ?? false} onSignedIn={signedIn} />
  return (
    <UserContext.Provider
      value={{
        user: state.user ?? GUEST,
        guest: !state.user,
        signOut,
        signIn: () => setSigningIn(true),
        updateUser: (user) => setState({ setup: false, user, guest: state.guest }),
      }}
    >
      {children}
      {signingIn && (
        <LoginDialog sso={state.sso?.enabled ?? false} onSignedIn={signedIn} onClose={() => setSigningIn(false)} />
      )}
    </UserContext.Provider>
  )
}
