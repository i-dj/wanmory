import { useCallback, useEffect, useState } from 'react'
import { EMBEDDED, fromHost, withBase, withoutBase } from '@/lib/base'

// usePath 是最简单的前端路由：用 history API 切换地址（后端对所有页面地址都返回 index.html），
// 浏览器的前进、后退也能用。页面少，用不着路由库。内嵌进 YesNAS 时地址栏里多一段前缀（见 lib/base），这里的 path 不带它；
// 每次换页告诉外面的 YesNAS 现在在哪一页（它写进自己的地址，刷新后还在这一页），它也可以让这里换页（⌘K 搜索的结果）
export function usePath() {
  const [path, setPath] = useState(() => withoutBase(location.pathname))

  useEffect(() => {
    const onPop = () => setPath(withoutBase(location.pathname))
    window.addEventListener('popstate', onPop)
    return () => window.removeEventListener('popstate', onPop)
  }, [])

  useEffect(() => {
    if (EMBEDDED) tellHost(path)
  }, [path])

  // to 可以带 #，例如 /settings#update：切到那一页再滚到那一块（已经在那一页时直接滚过去）
  const navigate = useCallback((to: string) => {
    const url = new URL(withBase(to), location.href)
    if (url.pathname === location.pathname && url.hash === location.hash) return
    history.pushState(null, '', url.pathname + url.search + url.hash)
    setPath(withoutBase(url.pathname))
    if (!url.hash) {
      window.scrollTo(0, 0)
      return
    }
    requestAnimationFrame(() => document.getElementById(url.hash.slice(1))?.scrollIntoView({ block: 'start' }))
  }, [])

  useEffect(() => {
    if (!EMBEDDED) return
    const onMessage = (e: MessageEvent) => {
      const m = e.data as { type?: string; path?: unknown } | null
      if (!fromHost(e) || e.origin !== location.origin || m?.type !== 'app:navigate') return
      if (typeof m.path === 'string' && m.path.startsWith('/') && !m.path.startsWith('//')) navigate(m.path)
    }
    window.addEventListener('message', onMessage)
    return () => window.removeEventListener('message', onMessage)
  }, [navigate])

  return [path, navigate] as const
}

// tellHost 告诉外面的 YesNAS 页面现在在哪一页（不带前缀，例如 /album/xxx）。只发给同一个网站的外层页面
function tellHost(path: string) {
  if (window.parent === window) return
  window.parent.postMessage({ type: 'app:path', path: path + location.hash }, location.origin)
}
