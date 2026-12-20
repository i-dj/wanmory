// 弹窗、大图打开时背后的页面不滚动。
// 页面一直留着滚动条的位置（index.css 里 html 是 overflow-y: scroll），锁住时滚动条去掉，
// 同时在右边补上同样宽的空白，页面和按钮不往右挪。好几个弹窗叠着时，最后一个关掉才解锁
// 内嵌进 YesNAS 时 scrollbar-gutter: stable 会一直留着滚动条的位置，再补空白就补了两份，页面往左挪；所以锁住时先不留（auto）。
// 宽度也记在 --lock-gap 上：固定在窗口右边、正中的东西（选择栏、时间线）不受补的空白影响，自己让开这么多（见 index.css）
let locks = 0
let saved: { overflow: string; paddingRight: string; scrollbarGutter: string } | null = null

export function lockScroll(): () => void {
  const html = document.documentElement
  if (locks++ === 0) {
    const gutter = window.innerWidth - html.clientWidth // 滚动条的宽度；手机、触控板上滚动条不占位置，是 0
    saved = {
      overflow: html.style.overflow,
      paddingRight: html.style.paddingRight,
      scrollbarGutter: html.style.scrollbarGutter,
    }
    html.style.overflow = 'hidden'
    html.style.scrollbarGutter = 'auto'
    if (gutter > 0) {
      html.style.paddingRight = `${gutter}px`
      html.style.setProperty('--lock-gap', `${gutter}px`)
    }
  }
  let released = false
  return () => {
    if (released) return
    released = true
    if (--locks > 0 || !saved) return
    html.style.overflow = saved.overflow
    html.style.paddingRight = saved.paddingRight
    html.style.scrollbarGutter = saved.scrollbarGutter
    html.style.removeProperty('--lock-gap')
    saved = null
  }
}
