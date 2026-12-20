import { useEffect, useSyncExternalStore } from 'react'

// 内嵌进 YesNAS（npm run build:yesnas，模式 yesnas）：万象挂在 YesNAS 的一个路径下（例如 /apps/photos/），
// 外观跟着 YesNAS 走。后端在 index.html 里写上 <base href="/apps/photos/">（见 server/internal/webui），
// 页面地址、接口地址都要带上这个前缀。单独运行时前缀是空的，什么都不变
export const EMBEDDED = import.meta.env.MODE === 'yesnas'

export const BASE = EMBEDDED ? new URL(document.baseURI).pathname.replace(/\/+$/, '') : ''

// withBase 给站内地址（/api/…、/album/…）加上前缀
export const withBase = (path: string) => BASE + path

// withoutBase 把浏览器地址栏里的路径去掉前缀，变回 /album/… 这样的页面地址
export function withoutBase(path: string) {
  if (!BASE) return path
  if (path === BASE) return '/'
  return path.startsWith(BASE + '/') ? path.slice(BASE.length) : path
}

// 内嵌进 YesNAS 时，看大图、幻灯片、成长延时这些占满整个窗口的画面打开着：请 YesNAS 把框放大到整个窗口（盖住它的顶栏），关掉后还原。
// 可能叠着开（大图里再放幻灯片），数着开了几个
let immersive = 0
export function useImmersive() {
  useEffect(() => {
    if (!EMBEDDED) return
    const tell = () => window.parent.postMessage({ type: 'app:immersive', on: immersive > 0 }, location.origin)
    immersive++
    tell()
    return () => {
      immersive--
      tell()
    }
  }, [])
}

// 内嵌进 YesNAS 时，页面顶栏上的按钮都一样高（32px，和 YesNAS 自己的小按钮一样）；触屏上还是原来的大小，好点。
// TOOLBAR_BUTTON 是写着字的（「新建相册」「添加照片」「全部永久删除」……），TOOLBAR_ICON 是只有图标的（日历、排序、筛选……）
export const TOOLBAR_BUTTON =
  EMBEDDED &&
  'pointer-fine:h-8 pointer-fine:gap-1.5 pointer-fine:rounded-md pointer-fine:px-3 pointer-fine:text-caption'
export const TOOLBAR_ICON = EMBEDDED && 'pointer-fine:size-8'

// tellHost 给外面的 YesNAS 发一条消息
export const tellHost = (message: object) => window.parent.postMessage(message, location.origin)

// 外面的 YesNAS 会不会替我们显示提示（app:toast）、确认框（app:confirm）和上传（app:uploads，见 hostUploads.ts）：它在 app:inset 里带上 tasks。
// 旧版本不会，这时还是自己显示
let hostTasks = false
let onOrder: (order: string) => void = () => {}
const hostListeners = new Set<() => void>()
export const hasHostTasks = () => hostTasks
export const useHostTasks = () =>
  useSyncExternalStore((l) => {
    hostListeners.add(l)
    return () => hostListeners.delete(l)
  }, hasHostTasks)

// askHost 请 YesNAS 用它的确认框问一句：确定是 { checked }（checkText 那个复选框勾没勾），取消、关掉是 null。问完把键盘焦点要回来，不然方向键、空格这些快捷键要先点一下页面才有用
type HostAnswer = { checked: boolean } | null
const asked = new Map<string, (answer: HostAnswer) => void>()
let nextAsk = 1
export function askHost(question: {
  title: string
  desc?: string
  confirmText: string
  cancelText: string
  checkText?: string // 给了就多一个复选框，默认不勾
  checkHint?: string
  danger: boolean
}) {
  return new Promise<HostAnswer>((resolve) => {
    const id = String(nextAsk++)
    asked.set(id, resolve)
    tellHost({ type: 'app:confirm', id, ...question })
  })
}
function answered(id: string, answer: HostAnswer) {
  const resolve = asked.get(id)
  if (!resolve) return
  asked.delete(id)
  window.focus()
  resolve(answer)
}

// setHostAvatar 把头像也换到 YesNAS 的账号上（app:avatar）。image 是裁好的小图（data:image/…）；没换成抛出原因
const avatars = new Map<string, (error: string | null) => void>()
export function setHostAvatar(image: string) {
  return new Promise<void>((resolve, reject) => {
    const id = String(nextAsk++)
    const done = (error: string | null) => {
      if (!avatars.delete(id)) return
      window.clearTimeout(timer)
      if (error === null) resolve()
      else reject(new Error(error))
    }
    const timer = window.setTimeout(() => done('YesNAS'), 15_000)
    avatars.set(id, done)
    tellHost({ type: 'app:avatar', id, image })
  })
}

// onHostTasks：order 在 YesNAS 的后台任务里点了暂停、继续这些时调用，ready 在知道它会显示时调用
export function onHostTasks(order: (order: string) => void, ready: () => void) {
  onOrder = order
  hostListeners.add(ready)
}

// YesNAS 的顶栏是磨砂半透明的，框伸到它下面，照片滚上去时透出来。它告诉我们顶栏多高（app:inset），
// 记在 --host-top 上，页面顶上留出这么多，固定栏停在它下面（见 index.css 的 :root.embedded）。打开时先问一次
if (EMBEDDED && window.parent !== window) {
  window.addEventListener('message', (e) => {
    const m = e.data as {
      type?: string
      top?: unknown
      tasks?: unknown
      order?: unknown
      id?: unknown
      ok?: unknown
      checked?: unknown
      error?: unknown
    } | null
    if (e.origin !== location.origin || !fromHost(e)) return
    if (m?.type === 'app:upload' && typeof m.order === 'string') return onOrder(m.order)
    if (m?.type === 'app:confirmed' && typeof m.id === 'string')
      return answered(m.id, m.ok === true ? { checked: m.checked === true } : null)
    if (m?.type === 'app:avatar-set' && typeof m.id === 'string')
      return avatars.get(m.id)?.(m.ok === true ? null : String(m.error ?? ''))
    if (m?.type !== 'app:inset' || typeof m.top !== 'number') return
    if (m.tasks === true && !hostTasks) {
      hostTasks = true
      hostListeners.forEach((l) => l())
    }
    document.documentElement.style.setProperty('--host-top', `${m.top}px`)
    try {
      localStorage.setItem('wanmory.hostTop', String(Math.round(m.top)))
    } catch {
      /* 存不了就算了 */
    }
  })
  window.parent.postMessage({ type: 'app:hello' }, location.origin)
}

// fromHost：这条消息是外面的 YesNAS 发来的。iOS 的 Safari 里，外面的页面发进框里的消息，e.source 有时是框自己的 window
// 而不是 window.parent（实测 iPhone 上 app:inset 收到时 source 是自己），所以两种都认；同源已经由 e.origin 保证
export function fromHost(e: MessageEvent) {
  return e.source === window.parent || e.source === window
}
