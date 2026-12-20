import { useEffect, useState, type CSSProperties, type ImgHTMLAttributes } from 'react'
import { EMBEDDED } from '@/lib/base'
import { cx } from '@/lib/cx'

const FADE_MS = 500

// Blur 是照片清晰的图下载好之前的占位：服务器给的 20 像素小图（跟着列表一起来的，马上就有）铺满格子、模糊开，
// 看得出颜色和轮廓，不是一块灰。放在 relative overflow-hidden 的格子里，照片盖在它上面。
// big 是大横幅用的，模糊得更开。只在内嵌进 YesNAS 时有，独立的相册还是原来的底色
export function Blur({ blur, big, style }: { blur?: string; big?: boolean; style?: CSSProperties }) {
  if (!EMBEDDED || !blur) return null
  return (
    <img
      src={`data:image/webp;base64,${blur}`}
      alt=""
      draggable={false}
      style={style}
      // 放大一点：模糊后边缘会透出底色，裁到格子外面
      className={cx(
        'pointer-events-none absolute inset-0 size-full scale-115 object-cover',
        big ? 'blur-2xl' : 'blur-md',
      )}
    />
  )
}

// SoftImage 是先模糊、再清晰的照片：底下铺 Blur，下载好后淡入盖上去，淡完拿掉 Blur。
// 浏览器缓存里已经有的直接显示。没有小图时就是普通的 <img>。className 里要有 absolute inset-0
export default function SoftImage({
  blur,
  big,
  ...img
}: Omit<ImgHTMLAttributes<HTMLImageElement>, 'onLoad'> & { blur?: string; big?: boolean }) {
  const [state, setState] = useState<'wait' | 'fade' | 'done'>('wait')
  useEffect(() => {
    if (state !== 'fade') return
    const timer = setTimeout(() => setState('done'), FADE_MS)
    return () => clearTimeout(timer)
  }, [state])
  if (!EMBEDDED || !blur) return <img {...img} />
  return (
    <>
      {state !== 'done' && <Blur blur={blur} big={big} style={img.style} />}
      <img
        {...img}
        ref={(el) => {
          if (el?.complete && el.naturalWidth && state === 'wait') setState('done')
        }}
        onLoad={() => setState((s) => (s === 'wait' ? 'fade' : s))}
        style={{
          ...img.style,
          opacity: state === 'wait' ? 0 : 1,
          ...(state !== 'done' && { transition: `opacity ${FADE_MS}ms ease-out` }),
        }}
      />
    </>
  )
}
