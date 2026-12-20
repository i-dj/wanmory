import SoftImage, { Blur } from '@/components/ui/SoftImage'
import { ArrowRight, Sparkles } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useElementSize } from '@/hooks/useElementSize'
import { type Asset, assetDates, type Filter, listAssets, previewUrl, thumbnailUrl, localGeo } from '@/lib/api'
import { findMemories, type Memory } from '@/lib/memories'
import { useCurrentUser } from '@/lib/session'
import { EMBEDDED } from '@/lib/base'
import { frameFace } from '@/lib/frame'
import { BANNER, BannerCaption, BannerControls, BannerShade } from './Banner'
import { memoryPath } from '@/lib/views'
import { t } from '@/i18n'

// MemoriesStrip 是图库精选轮播下面的「那年今天」：往年今天前后拍的照片，一年一张卡片，近的在前。
// 一行放得下几张显示几张，一起撑满一行，不横着滚。
// 每张卡片是那几天里最好看的一张照片铺满，左下角一行小字「三年前的今天」，下面是地点和日期（没有地点只写日期），
// 鼠标移上去右下角出箭头；点进去看那几天的所有照片（可以直接播放幻灯片）。没有回忆时什么都不显示
export default function MemoriesStrip({
  navigate,
  filter,
  onPlay,
}: {
  navigate: (to: string) => void
  filter: Pick<Filter, 'kinds' | 'uploaders'> // 筛选菜单选的类型、成员：回忆也只算这些照片
  onPlay: (memory: Memory) => void // 把那几天的照片放成幻灯片（内嵌进 YesNAS 时卡片上的 ▶）
}) {
  const { user } = useCurrentUser()
  const memories = useMemories(filter)
  useEffect(() => {
    if (!memories) return
    try {
      localStorage.setItem(KNOWN_KEY, memories.length ? '1' : '0')
      const blurs = memories.map((m) => m.covers[0]?.blur ?? '')
      localStorage.setItem(BLURS_KEY, JSON.stringify({ day: new Date().toDateString(), user: user.id, blurs }))
    } catch {
      /* 存不了就算了 */
    }
  }, [memories, user.id])
  // 上次有回忆的话，读的时候先占着位置，读到后原地换成卡片，下面的内容不会被撑下去、抖一下
  if (!memories) return readKnown() ? <MemoriesPlaceholder blurs={readBlurs(user.id)} /> : null
  if (!memories.length) return null
  if (EMBEDDED) return <MemoryBanner memories={memories} navigate={navigate} onPlay={onPlay} />
  return <Strip memories={memories} navigate={navigate} />
}

const BANNER_INTERVAL = 8000 // 有好几年的回忆时，每年停多久

// MemoryBanner 是内嵌进 YesNAS 时的「那年今天」：和 AI 精选并排的一张横幅，有好几年时在这一张里轮着放
// （鼠标停在上面时不换）。点照片看那几天的所有照片，▶ 直接播放
function MemoryBanner({
  memories,
  navigate,
  onPlay,
}: {
  memories: Loaded
  navigate: (to: string) => void
  onPlay: (memory: Memory) => void
}) {
  const [index, setIndex] = useState(0)
  const [paused, setPaused] = useState(false)
  const count = memories.length
  const current = index % count
  useEffect(() => {
    if (paused || count < 2) return
    const timer = setTimeout(() => setIndex((i) => (i + 1) % count), BANNER_INTERVAL)
    return () => clearTimeout(timer)
  }, [paused, count, index])
  const { memory } = memories[current]
  return (
    <section
      aria-label={t('那年今天')}
      className={`${BANNER} bg-line md:flex-[4]`}
      onMouseEnter={() => setPaused(true)}
      onMouseLeave={() => setPaused(false)}
    >
      {memories.map(({ memory: m, covers }, i) => (
        <button
          key={m.key}
          type="button"
          tabIndex={i === current ? 0 : -1}
          aria-hidden={i !== current}
          aria-label={`${m.label} ${m.detail}`}
          onClick={() => navigate(memoryPath(m.from.toISOString(), m.to.toISOString(), m.label))}
          className={`absolute inset-0 cursor-pointer transition-opacity duration-700 ease-out ${
            i === current ? 'z-[1]' : 'pointer-events-none opacity-0'
          }`}
        >
          <Cover asset={covers[0]} className="flex size-full" />
        </button>
      ))}
      <BannerShade />
      <BannerCaption
        key={memory.key}
        label={t('那年今天')}
        title={[cityOf(memories[current].covers[0]), memory.detail].filter(Boolean).join(' · ')}
        dots={count}
      />
      <BannerControls
        count={count}
        current={current}
        dotsLabel={t('那年今天')}
        dotLabel={(i) => memories[i].memory.label}
        onPick={setIndex}
        playLabel={t('播放回忆')}
        onPlay={() => onPlay(memory)}
      />
    </section>
  )
}

const cityOf = (a: Asset) => (a.geo?.city ? localGeo(a.geo).city : null)

const KNOWN_KEY = 'wanmory.hasMemories'
const readKnown = () => {
  try {
    return localStorage.getItem(KNOWN_KEY) === '1'
  } catch {
    return false
  }
}

// 今天看过的回忆，卡片的占位小图记在这里：再打开时一上来就是模糊的照片，不是一块灰。隔天回忆变了、换了账号就不用
const BLURS_KEY = 'wanmory.memoryBlurs'
function readBlurs(user: string): string[] {
  try {
    const saved = JSON.parse(localStorage.getItem(BLURS_KEY) ?? 'null')
    return saved?.day === new Date().toDateString() && saved.user === user ? saved.blurs : []
  } catch {
    return []
  }
}

function MemoriesPlaceholder({ blurs }: { blurs: string[] }) {
  const row = useRef<HTMLDivElement>(null)
  const { width } = useElementSize(row)
  if (EMBEDDED)
    return (
      <section aria-hidden="true" className={`${BANNER} bg-fg/[0.04] md:flex-[4]`}>
        <Blur big blur={blurs[0]} />
      </section>
    )
  return (
    <section aria-hidden="true" className="mt-9 mb-6 w-full min-w-0">
      <h2 className="flex items-center gap-2 text-heading font-semibold">
        <Sparkles className="size-4 text-accent" strokeWidth={2} />
        {t('那年今天')}
      </h2>
      {/* 卡片那一行上下各有 p-1.5 的内边距，占位也留出，换成卡片时高度才一样 */}
      <div className="mt-3 py-1.5">
        <div ref={row} className="flex gap-4.5">
          {(blurs.length ? blurs.slice(0, fitIn(width, blurs.length)) : ['']).map((blur, i) => (
            <div key={i} className="relative h-40 min-w-0 flex-1 overflow-hidden rounded-2xl bg-fg/[0.04] md:h-44">
              <Blur big blur={blur} />
            </div>
          ))}
        </div>
      </div>
    </section>
  )
}

const CARD_MIN = 288 // 每张卡片至少这么宽（px）
const GAP = 18 // 卡片之间的空隙（gap-4.5）
const fitIn = (width: number, all: number) => (width ? Math.max(1, Math.floor((width + GAP) / (CARD_MIN + GAP))) : all)

// Strip 是有回忆时的那一排：量出这一行有多宽，放得下几张就显示几张（每张不窄于 CARD_MIN），一起撑满一行；
// 放不下的不显示，不横着滚，也没有滚动条。窗口变宽时多显示几张
function Strip({
  memories,
  navigate,
}: {
  memories: NonNullable<ReturnType<typeof useMemories>>
  navigate: (to: string) => void
}) {
  const row = useRef<HTMLUListElement>(null)
  const { width } = useElementSize(row)
  const fit = fitIn(width, memories.length)
  return (
    <section aria-label={t('那年今天')} className="mt-9 mb-6 w-full min-w-0">
      <h2 className="flex items-center gap-2 text-heading font-semibold">
        <Sparkles className="size-4 text-accent" strokeWidth={2} />
        {t('那年今天')}
      </h2>
      {/* 四周留出 6 像素，指上去时卡片外面那圈框（隔 2 像素、粗 2 像素）不被切掉 */}
      <ul ref={row} className="-mx-1.5 mt-3 flex gap-4.5 overflow-hidden p-1.5">
        {memories.slice(0, fit).map(({ memory, covers }) => (
          <li key={memory.key} className="min-w-0 flex-1">
            <MemoryCard
              memory={memory}
              covers={covers}
              onOpen={() => navigate(memoryPath(memory.from.toISOString(), memory.to.toISOString(), memory.label))}
            />
          </li>
        ))}
      </ul>
    </section>
  )
}

// MemoryCard：一张照片铺满大圆角卡片，下面压一层渐暗，写「三年前的今天」、地点和日期
// lowQuality 和服务端精选的画质要求一样（server/internal/assets/highlights.go 的 lowQuality）：
// PNG（截图、存下来的图）、不到 300 万像素、文件不到 500 KB 或者每像素不到 0.05 字节
function lowQuality(a: Asset) {
  if (a.type !== 'image') return false
  const pixels = (a.width ?? 0) * (a.height ?? 0)
  return a.mime_type === 'image/png' || pixels < 3_000_000 || a.file_size < 500 * 1024 || a.file_size < pixels * 0.05
}

function MemoryCard({ memory, covers, onOpen }: { memory: Memory; covers: Asset[]; onOpen: () => void }) {
  const [main] = covers
  const geo = main?.geo?.city ? localGeo(main.geo) : null
  const place = geo ? [geo.city, geo.country].filter(Boolean).join(' · ') : null
  return (
    <button
      type="button"
      onClick={onOpen}
      className="group relative block h-40 w-full cursor-pointer overflow-hidden rounded-2xl bg-line text-left ring-accent ring-offset-2 ring-offset-page outline-none focus-visible:ring-2 md:h-44"
    >
      {main && <Cover asset={main} className="flex size-full" />}
      <span className="pointer-events-none absolute inset-x-0 bottom-0 flex items-end gap-3 bg-linear-to-t from-black/80 via-black/35 to-transparent px-5.5 pt-20 pb-5 text-white">
        <span className="min-w-0 flex-1">
          <span className="block text-chip font-medium text-white/85">{memory.label}</span>
          <span className="mt-1.5 block truncate text-heading leading-tight font-semibold text-shadow-sm">
            {place ?? memory.detail}
          </span>
          {place && <span className="mt-1.5 block text-body text-white/75 tabular-nums">{memory.detail}</span>}
        </span>
        <ArrowRight
          className="mb-1 size-6 shrink-0 -translate-x-2 opacity-0 transition duration-300 group-hover:translate-x-0 group-hover:opacity-100"
          strokeWidth={1.8}
        />
      </span>
    </button>
  )
}

function Cover({ asset, className }: { asset: Asset; className: string }) {
  const box = useRef<HTMLSpanElement>(null)
  const { width, height } = useElementSize(box)
  return (
    <span ref={box} className={`${className} relative min-w-0 overflow-hidden`}>
      <SoftImage
        key={asset.id}
        big
        blur={asset.blur}
        src={thumbnailUrl(asset)}
        srcSet={`${thumbnailUrl(asset)} 480w, ${previewUrl(asset)} 1440w`}
        sizes="(min-width: 48rem) 50vw, 100vw"
        alt=""
        loading="lazy"
        draggable={false}
        // 卡片又宽又矮：裁的时候对准人脸，不把头裁掉
        style={EMBEDDED && width ? frameFace(asset, { w: width, h: height }) : undefined}
        className="absolute inset-0 size-full object-cover transition-transform duration-500 group-hover:scale-105"
      />
    </span>
  )
}

// 读到的回忆记在这里，切到别的分类再回到图库时直接显示，不用等、照片也不会被挤下去再弹回来。
// 一天里日子不变，回忆也不会变；隔天打开时重新读
type Loaded = { memory: Memory; covers: Asset[] }[]
let cache: { key: string; list: Loaded } | null = null
const today = () => new Date().toDateString()

// useMemories 读按天的数量找出回忆，再给每个回忆挑一张封面（那几天里最好看的）
// 筛选菜单选了类型、成员时，只按这些照片找回忆（选了 liao 就只有 liao 传的照片的回忆）
function useMemories(filter: Pick<Filter, 'kinds' | 'uploaders'>) {
  const key = `${today()}|${JSON.stringify(filter)}`
  const [state, setState] = useState<{ key: string; list: Loaded } | null>(() => (cache?.key === key ? cache : null))
  useEffect(() => {
    if (cache?.key === key) {
      setState(cache)
      return
    }
    let alive = true
    void (async () => {
      try {
        const memories = findMemories(await assetDates({ ...filter, dated: true }, 'day'))
        const withCovers = await Promise.all(
          memories.map(async (memory) => {
            const page = await listAssets(
              { ...filter, from: memory.from.toISOString(), to: memory.to.toISOString(), dated: true },
              null,
              24,
            )
            // 封面用最好看的一张（CLIP 打的 beauty，收藏、星级加分）；视频的缩略图是第一帧，常常不好看，
            // 截图、小图、压坏了的（lowQuality）画质差，都排在后面
            const score = (a: Asset) =>
              (a.beauty ?? 0.3) +
              (a.favorite ? 0.25 : 0) +
              a.rating * 0.05 -
              (a.type === 'video' ? 1 : 0) -
              (lowQuality(a) ? 1 : 0)
            const photos = page.items.filter((a) => a.has_thumbnail).sort((a, b) => score(b) - score(a))
            return { memory, covers: photos.slice(0, 1) }
          }),
        )
        const loaded = withCovers.filter((m) => m.covers.length > 0)
        cache = { key, list: loaded }
        if (alive) setState(cache)
      } catch (e) {
        console.error('读取那年今天失败', e)
      }
    })()
    return () => {
      alive = false
    }
    // filter 的内容都在 key 里
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key])
  return state?.key === key ? state.list : null
}
