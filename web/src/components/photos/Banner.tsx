import { Play } from 'lucide-react'
import type { ReactNode } from 'react'
import { cx } from '@/lib/cx'

// 内嵌进 YesNAS 时图库顶上并排的两张横幅（AI 精选、那年今天）共用的几块：大小、左下角的字、右下角的播放和小圆点。
// 外面那一行（BANNER_ROW）里只有一张时它自己铺满整行；手机上一上一下
export const BANNER_ROW = 'mt-5 mb-3 flex flex-col gap-3 md:flex-row'
export const BANNER = 'group relative h-52 min-w-0 overflow-hidden rounded-[14px] md:h-[clamp(13rem,19vw,18rem)]'

// BannerCaption：一行小字，下面一行大一些的标题，都是白字，不加底色
// dots 是右下角小圆点的个数，标题让开它们
export function BannerCaption({ label, title, dots = 8 }: { label: string; title: string; dots?: number }) {
  return (
    <span
      className={cx(
        'caption-in pointer-events-none absolute bottom-0 left-0 z-[3] block max-w-full p-5 pr-18 text-left text-white',
        dots > 3 ? 'md:pr-38' : 'md:pr-24',
      )}
    >
      <span className="block truncate text-chip text-white/85">{label}</span>
      <span className="mt-0.5 block truncate text-[18px] leading-snug font-semibold text-shadow-sm">{title}</span>
    </span>
  )
}

// BannerShade 把照片下面压暗，白字在亮的照片上也看得清
export const BannerShade = () => (
  <span className="pointer-events-none absolute inset-0 z-[2] bg-linear-to-t from-black/70 via-black/10 to-transparent" />
)

// BannerControls：右下角。几张轮着放时前面是小圆点（手机上不放，留给标题），最右边是播放
export function BannerControls({
  count,
  current,
  dotsLabel,
  dotLabel,
  onPick,
  playLabel,
  onPlay,
}: {
  count: number
  current: number
  dotsLabel: string
  dotLabel: (i: number) => string
  onPick: (i: number) => void
  playLabel: string
  onPlay: () => void
}): ReactNode {
  return (
    <div className="absolute right-5 bottom-5 z-[3] flex items-center gap-3">
      {count > 1 && (
        <div className="hidden items-center gap-1 md:flex" role="tablist" aria-label={dotsLabel}>
          {Array.from({ length: count }, (_, i) => (
            <button
              key={i}
              type="button"
              role="tab"
              aria-selected={i === current}
              aria-label={dotLabel(i)}
              onClick={() => onPick(i)}
              className={cx(
                'h-1 rounded-full transition-all duration-300',
                i === current ? 'w-3 bg-white' : 'w-1 bg-white/45 hover:bg-white/75',
              )}
            />
          ))}
        </div>
      )}
      <button
        type="button"
        onClick={onPlay}
        aria-label={playLabel}
        title={playLabel}
        className="grid size-9 place-items-center rounded-full border border-white/80 bg-black/20 text-white transition hover:bg-black/45"
      >
        <Play className="size-3.5 translate-x-px" fill="currentColor" strokeWidth={0} />
      </button>
    </div>
  )
}
