import { useEffect, useRef, type RefObject } from 'react'

// iPad 的 Safari 全屏时自己在左上角放一个 ✕，正好压在我们的关闭按钮上。
// 所以那里藏掉我们的（index.css 里的 .under-system-close），点系统的 ✕（或下滑）退出全屏时直接关掉播放。
// 只有 iPhone、iPad 的 WebKit 认识 -webkit-touch-callout；电脑和安卓照旧。
// 返回的函数在自己退出全屏之前调一下，这一次不算关闭。
export function useSystemClose(root: RefObject<HTMLElement | null>, close: () => void) {
  const latest = useRef(close)
  const keep = useRef(false)
  useEffect(() => {
    latest.current = close
  })
  useEffect(() => {
    if (!CSS.supports('-webkit-touch-callout', 'none')) return
    let entered = false
    const onChange = () => {
      if (document.fullscreenElement && document.fullscreenElement === root.current) entered = true
      else if (entered && !document.fullscreenElement) {
        entered = false
        if (!keep.current) latest.current()
        keep.current = false
      }
    }
    document.addEventListener('fullscreenchange', onChange)
    return () => document.removeEventListener('fullscreenchange', onChange)
  }, [root])
  return () => {
    keep.current = true
  }
}
