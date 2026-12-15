import { useEffect } from 'react'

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

// YesNAS 的顶栏是磨砂半透明的，框伸到它下面，照片滚上去时透出来。它告诉我们顶栏多高（app:inset），
// 记在 --host-top 上，页面顶上留出这么多，固定栏停在它下面（见 index.css 的 :root.embedded）。打开时先问一次
if (EMBEDDED && window.parent !== window) {
  window.addEventListener('message', (e) => {
    const m = e.data as { type?: string; top?: unknown } | null
    if (e.origin !== location.origin || !fromHost(e) || m?.type !== 'app:inset' || typeof m.top !== 'number') return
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
