import { ChevronLeft, ChevronRight, EyeOff, Play } from 'lucide-react'
import { EMBEDDED } from '@/lib/base'
import { useEffect, useLayoutEffect, useState } from 'react'
import {
  type Asset,
  type Filter,
  highlights,
  largeUrl,
  previewUrl,
  skipHighlight,
  thumbnailUrl,
  localGeo,
} from '@/lib/api'
import { cx } from '@/lib/cx'
import { showError } from '@/lib/dialog'
import { frame, type Size } from '@/lib/frame'
import { cameraName, formatExposure, lensName, viewerDate } from '@/lib/format'
import { useCurrentUser } from '@/lib/session'
import SoftImage, { Blur } from '@/components/ui/SoftImage'
import { BANNER, BannerCaption, BannerControls, BannerShade } from './Banner'
import SharerAvatar from './SharerAvatar'
import { t as tr } from '@/i18n'

const KNOWN_KEY = 'wanmory.hasHighlights'
const readKnown = () => {
  try {
    return localStorage.getItem(KNOWN_KEY) === '1'
  } catch {
    return false
  }
}

// 这次就挑好下次打开时第一张放哪张，记下它的占位小图：下次一上来就是这张照片的模糊图，读到后原地变清晰。
// 每次还是不一样的照片。换了账号、筛选条件就不用
const NEXT_KEY = 'wanmory.nextHighlight'
type Next = { for: string; id: string; blur: string; position?: string }
function readNext(who: string): Next | null {
  try {
    const next = JSON.parse(localStorage.getItem(NEXT_KEY) ?? 'null') as Next | null
    return EMBEDDED && next?.for === who ? next : null
  } catch {
    return null
  }
}

// 精选还在读：占着和轮播一样大的位置，铺着第一张的模糊图（没有记下来的就是淡淡的底）
function HighlightsPlaceholder({ next }: { next: Next | null }) {
  return (
    <section
      aria-hidden="true"
      className={
        EMBEDDED ? cx(BANNER, 'md:flex-[5]') : 'mt-7 overflow-hidden rounded-2xl border border-line bg-surface'
      }
    >
      <div
        className={cx(
          'relative w-full overflow-hidden bg-fg/[0.04]',
          EMBEDDED ? 'h-full' : 'aspect-[16/9] max-h-[24rem] md:aspect-[3.2/1]',
        )}
      >
        <Blur big blur={next?.blur} style={{ objectPosition: next?.position }} />
      </div>
    </section>
  )
}

const INTERVAL = 6000 // 每张停多久
const SHOWN = 8 // 最多放几张（多要几张，铺不满的拿掉后还够）

// HighlightsCarousel 是图库最上面的精选轮播：AI 觉得拍得最好的几张横图（怎么挑见服务器的 highlights.go：
// CLIP 比「摄影作品」和「普通生活照」，收藏、星级加分，同一天只取一张），一张铺满大卡片，几秒换一张
// （淡入淡出、慢慢推近）；鼠标停在上面时不换。AI 挑得不对时，鼠标移上去右上角点「不再精选」，这张以后不出现。
// 左下角写「精选 · 01」、拍摄时间、地点（没有地点写日期）、相机、镜头、参数。
// 下面一条：左边进度点，右边每张的小图，点哪张换到哪张。点大图在查看器里打开，▶ 把精选放成幻灯片
export default function HighlightsCarousel({
  filter,
  onOpen,
  onPlay,
}: {
  filter: Pick<Filter, 'kinds' | 'uploaders'>
  onOpen: (list: Asset[], index: number) => void
  onPlay: () => void // 播放精选：最多 100 张的精选幻灯片（不只是轮播里这几张），PhotosPage 去读
}) {
  const { guest, user } = useCurrentUser()
  const who = `${user.id}|${JSON.stringify(filter)}`
  const [loaded, remove] = useHighlights(filter, who)
  const [index, setIndex] = useState(0)
  const [paused, setPaused] = useState(false)
  const [stage, setStage] = useState<HTMLDivElement | null>(null)
  const size = useSize(stage)
  // 铺满时会切到人的照片拿掉（要知道画面多大才算得出来），最多放 SHOWN 张
  const list = loaded && (size ? loaded.filter((a) => frame(a, size)) : loaded).slice(0, SHOWN)
  const count = list ? list.length : 0
  const current = count ? index % count : 0

  useEffect(() => {
    if (paused || count < 2) return
    const t = setTimeout(() => setIndex((i) => (i + 1) % count), INTERVAL)
    return () => clearTimeout(t)
  }, [paused, count, index])

  // 上次有精选的话，读的时候先占着位置（一块淡淡的底），读到后原地换成照片，下面的内容不会被撑下去、抖一下；
  // 没读到就不占位（以前没有过精选的人不会多出一块空）
  useEffect(() => {
    if (!loaded) return
    try {
      localStorage.setItem(KNOWN_KEY, count ? '1' : '0')
      if (!EMBEDDED || !list || !size) return
      const next = list[count > 1 ? 1 + Math.floor(Math.random() * (count - 1)) : 0]
      if (!next?.blur) return
      const position = frame(next, size)?.objectPosition
      localStorage.setItem(NEXT_KEY, JSON.stringify({ for: who, id: next.id, blur: next.blur, position }))
    } catch {
      /* 存不了就算了 */
    }
    // list、size 变了不用重挑，张数变了才要
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [loaded, count, !size])
  if (!loaded) return !guest && readKnown() ? <HighlightsPlaceholder next={readNext(who)} /> : null
  if (!list || count === 0) return null
  const go = (d: number) => setIndex((current + d + count) % count)
  const asset = list[current]

  return (
    <section
      aria-label={tr('精选照片')}
      aria-roledescription={tr('轮播')}
      className={
        EMBEDDED
          ? cx(BANNER, 'md:flex-[5]')
          : 'mt-7 overflow-hidden rounded-2xl border border-line bg-surface shadow-[0_8px_24px_rgba(30,24,20,0.1)]'
      }
      onMouseEnter={() => setPaused(true)}
      onMouseLeave={() => setPaused(false)}
    >
      <div
        ref={setStage}
        className={cx(
          'group relative w-full overflow-hidden bg-black',
          EMBEDDED ? 'h-full' : 'aspect-[16/9] max-h-[24rem] md:aspect-[3.2/1]',
        )}
      >
        {/* 所有精选叠在一起，当前这张淡入；离当前远的先不加载大图 */}
        {list.map((a, i) => (
          <button
            key={a.id}
            type="button"
            tabIndex={i === current ? 0 : -1}
            aria-hidden={i !== current}
            aria-label={tr('打开这张照片')}
            onClick={() => onOpen(list, i)}
            className={cx(
              'absolute inset-0 cursor-pointer transition-opacity duration-700 ease-out',
              i === current ? 'z-[1] opacity-100' : 'pointer-events-none opacity-0',
            )}
          >
            {Math.abs(i - current) <= 1 || (current === 0 && i === count - 1) || (current === count - 1 && i === 0) ? (
              <Slide asset={a} size={size} active={i === current} />
            ) : null}
          </button>
        ))}
        {/* 下面和左边压暗，白字在亮的照片上也看得清 */}
        {EMBEDDED ? (
          <BannerShade />
        ) : (
          <>
            <div className="pointer-events-none absolute inset-0 z-[2] bg-linear-to-t from-black/75 via-black/20 to-transparent" />
            <div className="pointer-events-none absolute inset-0 z-[2] bg-linear-to-r from-black/40 to-transparent to-55%" />
          </>
        )}

        {count > 1 && (
          <>
            <ArrowButton side="left" onClick={() => go(-1)} />
            <ArrowButton side="right" onClick={() => go(1)} />
          </>
        )}

        {!guest && (
          <button
            type="button"
            onClick={() => {
              skipHighlight(asset.id).then(
                () => remove(asset.id),
                (e) => showError(tr('没有改成功'), e),
              )
            }}
            className="absolute top-4 right-4 z-[3] flex items-center gap-1.5 rounded-full border border-white/20 bg-black/35 px-3 py-1.5 text-chip text-white/90 opacity-0 backdrop-blur-md transition group-hover:opacity-100 pointer-coarse:opacity-100 hover:bg-black/55 focus-visible:opacity-100 md:top-5 md:right-6"
          >
            <EyeOff className="size-3.5" />
            {tr('不再精选')}
          </button>
        )}

        <Caption key={asset.id} asset={asset} n={current + 1} />
        {/* 内嵌进 YesNAS 时下面没有那一条：播放和切换的小圆点放在图上右下角 */}
        {EMBEDDED && (
          <BannerControls
            count={count}
            current={current}
            dotsLabel={tr('切换精选')}
            dotLabel={(i) => tr('第 {v0} 张', { v0: i + 1 })}
            onPick={setIndex}
            playLabel={tr('播放精选幻灯片（最多 100 张）')}
            onPlay={onPlay}
          />
        )}
      </div>

      <div className={cx('flex items-center gap-4 px-4 py-3 md:px-6', EMBEDDED && 'hidden')}>
        <button
          type="button"
          onClick={onPlay}
          className="flex shrink-0 items-center gap-2 rounded-full py-1 pr-2 text-body font-medium text-fg/85 transition-colors hover:text-fg"
          title={tr('播放精选幻灯片（最多 100 张）')}
        >
          <span className="grid size-7 place-items-center rounded-full bg-accent text-on-accent">
            <Play className="size-3.5 translate-x-px" fill="currentColor" strokeWidth={0} />
          </span>
          {tr('AI 精选')}
        </button>
        <div className="flex items-center gap-1.5" role="tablist" aria-label={tr('切换精选')}>
          {list.map((a, i) => (
            <button
              key={a.id}
              type="button"
              role="tab"
              aria-selected={i === current}
              aria-label={tr('第 {v0} 张', { v0: i + 1 })}
              onClick={() => setIndex(i)}
              className={cx(
                'h-1.5 rounded-full transition-all duration-300',
                i === current ? 'w-7 bg-accent' : 'w-1.5 bg-fg/20 hover:bg-fg/40',
              )}
            />
          ))}
        </div>
        <div className="ml-auto hidden gap-2 md:flex">
          {list.map((a, i) => (
            <button
              key={a.id}
              type="button"
              tabIndex={-1}
              aria-label={tr('第 {v0} 张', { v0: i + 1 })}
              onClick={() => setIndex(i)}
              className={cx(
                'h-11 w-16 overflow-hidden rounded-lg ring-offset-2 ring-offset-surface transition',
                i === current ? 'ring-2 ring-accent' : 'opacity-60 hover:opacity-100',
              )}
            >
              <img src={thumbnailUrl(a)} alt="" loading="lazy" draggable={false} className="size-full object-cover" />
            </button>
          ))}
        </div>
      </div>
    </section>
  )
}

// Slide 是一张精选：铺满画面（frame 算好裁哪里），当前这张慢慢推近，推近的中心是人脸。
// 先放 1440 的预览图（早就有了，马上显示），2560 的大图下载好后淡入盖上去，大屏上才清楚
function Slide({ asset, size, active }: { asset: Asset; size: Size | null; active: boolean }) {
  const [sharp, setSharp] = useState(false)
  const style = size ? (frame(asset, size) ?? undefined) : undefined
  return (
    <span
      style={style?.transformOrigin ? { transformOrigin: style.transformOrigin } : undefined}
      className={cx(
        'absolute inset-0 transition-transform ease-out motion-reduce:transition-none',
        active ? 'scale-[1.06] duration-[7000ms]' : 'scale-100 duration-0',
      )}
    >
      <SoftImage
        big
        blur={asset.blur}
        src={previewUrl(asset)}
        alt=""
        draggable={false}
        style={style}
        className="absolute inset-0 size-full object-cover"
      />
      <img
        src={largeUrl(asset)}
        alt=""
        draggable={false}
        style={style}
        onLoad={() => setSharp(true)}
        // 浏览器缓存里已经有的图，可能在接上 onLoad 之前就加载完了
        ref={(el) => {
          if (el?.complete && el.naturalWidth && !sharp) setSharp(true)
        }}
        className={cx(
          'absolute inset-0 size-full object-cover transition-opacity duration-500',
          sharp ? 'opacity-100' : 'opacity-0',
        )}
      />
    </span>
  )
}

// useSize 量轮播画面多大（窗口变了跟着变），裁图要用
function useSize(el: HTMLElement | null): Size | null {
  const [size, setSize] = useState<Size | null>(null)
  // 第一次画出来之前就量好（layout effect）：不然先按居中画一次，量好后裁的位置再变，图就在画面里挪一下
  useLayoutEffect(() => {
    if (!el) return
    setSize({ w: el.clientWidth, h: el.clientHeight })
    const ro = new ResizeObserver(([e]) => setSize({ w: e.contentRect.width, h: e.contentRect.height }))
    ro.observe(el)
    return () => ro.disconnect()
  }, [el])
  return size
}

function ArrowButton({ side, onClick }: { side: 'left' | 'right'; onClick: () => void }) {
  const Icon = side === 'left' ? ChevronLeft : ChevronRight
  return (
    <button
      type="button"
      onClick={onClick}
      aria-label={side === 'left' ? tr('上一张') : tr('下一张')}
      className={cx(
        'absolute top-1/2 z-[3] grid size-11 -translate-y-1/2 place-items-center rounded-full border border-white/20 bg-black/30 text-white backdrop-blur-md transition group-hover:opacity-100 hover:bg-black/50 focus-visible:opacity-100 md:size-12',
        EMBEDDED ? 'opacity-0 pointer-coarse:opacity-70' : 'opacity-70', // 触屏上没有鼠标移上去，箭头一直显示
        side === 'left' ? 'left-4 md:left-6' : 'right-4 md:right-6',
      )}
    >
      <Icon className="size-5" strokeWidth={2} />
    </button>
  )
}

// Caption 是大图左下角的文字：换张时淡入、略微上移
function Caption({ asset, n }: { asset: Asset; n: number }) {
  const when = viewerDate(asset)
  if (EMBEDDED) {
    const city = asset.geo?.city ? localGeo(asset.geo).city : null
    return <BannerCaption label={tr('AI 精选')} title={[city, when.day].filter(Boolean).join(' · ')} />
  }
  const place = placeOf(asset)
  const c = asset.camera
  const camera = c && cameraName(c)
  const lens = c && lensName(c)
  const exposure = c
    ? [
        c.f_number && `f/${Number(c.f_number.toFixed(1))}`,
        c.exposure_time && formatExposure(c.exposure_time),
        c.iso && `ISO ${c.iso}`,
      ]
        .filter(Boolean)
        .join(' · ')
    : ''
  return (
    <div className="caption-in pointer-events-none absolute inset-x-0 bottom-0 z-[3] p-5 text-white md:px-9 md:pb-8">
      <div className="min-w-0">
        <div className="flex items-center gap-2.5 text-body">
          <span className="rounded-full bg-accent px-2.5 py-0.5 text-chip font-semibold text-on-accent">
            {`${tr('精选 ·')} ${String(n).padStart(2, '0')}`}
          </span>
          <span className="text-white/85 tabular-nums">
            {place ? when.day : when.weekday} {when.time}
          </span>
        </div>
        <h2 className="mt-3 flex min-w-0 items-center gap-3 text-title leading-tight font-semibold text-shadow-sm">
          <SharerAvatar asset={asset} className="size-8 text-body ring-2 ring-white/80 md:size-10" />
          <span className="truncate">{place ?? when.day}</span>
        </h2>
        <div className="mt-3.5 hidden flex-wrap gap-2 sm:flex">
          {[camera, lens, exposure].filter(Boolean).map((t) => (
            <span
              key={t as string}
              className="rounded-md border border-white/15 bg-black/35 px-3 py-1 text-chip text-white/90 backdrop-blur-sm"
            >
              {t}
            </span>
          ))}
        </div>
      </div>
    </div>
  )
}

// placeOf：「佛罗里达州 · Bay Lake」，没有州就写国家；没查到城市时为空
function placeOf(a: Asset): string | null {
  if (a.geo?.city) {
    const g = localGeo(a.geo)
    return [g.state ?? g.country, g.city].filter(Boolean).join(' · ')
  }
  return a.place_name || null
}

// 轮播每次打开网页都不一样：从分最高的 POOL 张里随机打乱，再挑能铺满的前 SHOWN 张。
// 打乱好的记在这里，切到别的页面再回到图库时还是这几张（不会一回来就换）；刷新网页时重新挑。
// remove 把点了「不再精选」的那张拿掉
const POOL = 40
let cache: { key: string; list: Asset[] } | null = null
function useHighlights(
  filter: Pick<Filter, 'kinds' | 'uploaders'>,
  who: string,
): [Asset[] | null, (id: string) => void] {
  const key = JSON.stringify(filter)
  const [state, setState] = useState(() => (cache?.key === key ? cache : null))
  useEffect(() => {
    if (cache?.key === key) {
      setState(cache)
      return
    }
    let alive = true
    highlights(filter, POOL)
      .then((list) => {
        const first = readNext(who)?.id // 占位时铺的是哪张，就从哪张开始
        cache = { key, list: shuffle(list).sort((a, b) => Number(b.id === first) - Number(a.id === first)) }
        if (alive) setState(cache)
      })
      .catch((e) => {
        console.error('读取精选照片失败', e)
        if (alive) setState({ key, list: [] }) // 读不到就不放，别一直占着一块空的；不记进 cache，下次再读
      })
    return () => {
      alive = false
    }
    // filter 的内容都在 key 里
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key])
  const remove = (id: string) => {
    if (!state) return
    cache = { key: state.key, list: state.list.filter((a) => a.id !== id) }
    setState(cache)
  }
  return [state?.key === key ? state.list : null, remove]
}

// shuffle 打乱顺序（Fisher–Yates），返回新数组
function shuffle<T>(list: T[]): T[] {
  const out = [...list]
  for (let i = out.length - 1; i > 0; i--) {
    const j = Math.floor(Math.random() * (i + 1))
    ;[out[i], out[j]] = [out[j], out[i]]
  }
  return out
}
