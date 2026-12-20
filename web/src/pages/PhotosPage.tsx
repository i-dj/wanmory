import { CalendarX, CircleUserRound, Images, Info, Play, SearchX } from 'lucide-react'
import { type RefObject, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import AddPhotosButton from '@/components/albums/AddPhotosButton'
import EmptyState from '@/components/ui/EmptyState'
import AlbumHead from '@/components/albums/AlbumHead'
import AlbumHero from '@/components/albums/AlbumHero'
import { BANNER_ROW } from '@/components/photos/Banner'
import type { InfoTarget } from '@/components/photos/AssetTile'
import DatePicker, { type DateRange } from '@/components/photos/DatePicker'
import DropOverlay from '@/components/photos/DropOverlay'
import BatchEditDialog from '@/components/photos/BatchEditDialog'
import { DEFAULT_SORT, FilterMenu, type SortBy, type SortChoice, SortMenu } from '@/components/photos/ViewMenus'
import { AreaFootprint } from '@/components/photos/AreaFootprint'
import HighlightsCarousel from '@/components/photos/HighlightsCarousel'
import MemoriesStrip from '@/components/photos/MemoriesStrip'
import PhotoGrid, { type GridHandle, type VisibleRange } from '@/components/photos/PhotoGrid'
import PhotoInfoCard from '@/components/photos/PhotoInfoCard'
import PhotoInfoPanel from '@/components/photos/PhotoInfoPanel'
import EmptyPhotos from '@/components/photos/EmptyPhotos'
import PhotoToolbar, { ViewTools } from '@/components/photos/PhotoToolbar'
import PhotoViewer from '@/components/photos/PhotoViewer'
import SelectionActions, { DeleteButton } from '@/components/photos/SelectionActions'
import SearchBox from '@/components/photos/SearchBox'
import SelectionBar from '@/components/photos/SelectionBar'
import SelectionCount from '@/components/photos/SelectionCount'
import Slideshow from '@/components/photos/Slideshow'
import TimelineScrubber from '@/components/photos/TimelineScrubber'
import UploadButton from '@/components/photos/UploadButton'
import PersonHead from '@/components/people/PersonHead'
import PersonHero from '@/components/people/PersonHero'
import StarFilter from '@/components/photos/StarFilter'
import { PlayButton } from '@/components/layout/PageHeader'
import { Button } from '@/components/ui/Modal'
import { MenuItem, ToolbarButton } from '@/components/ui/Popover'
import { useElementSize } from '@/hooks/useElementSize'
import { useFileDrop } from '@/hooks/useFileDrop'
import { useGridLayout } from '@/hooks/useGridLayout'
import { useInfiniteScroll } from '@/hooks/useInfiniteScroll'
import { useLibraryStatus } from '@/hooks/useLibraryStatus'
import { useMonthCounts } from '@/hooks/useMonthCounts'
import { usePersisted } from '@/hooks/usePersisted'
import { getFootprintFilter, setFootprintFilter } from '@/lib/footprintFilter'
import { getCurrentUserId, useCurrentUser } from '@/lib/session'
import { useSelection } from '@/hooks/useSelection'
import { useTimeline } from '@/hooks/useTimeline'
import { useUploadQueue } from '@/hooks/useUploadQueue'
import {
  addToAlbum,
  albumHero,
  type AlbumHeroPick,
  setAvatar,
  type Album,
  type Asset,
  type AssetPatch,
  type AssetStats,
  type AssetSummary,
  downloadAssets,
  type Filter,
  highlights,
  listAssets,
  type MediaKind,
  removeFromAlbum,
  canManageAlbum,
  isSynced,
  moveFaces,
  type MoveTarget,
  type Person,
  purgeAssets,
  purgePreview,
  updateAssets,
  thumbnailUrl,
} from '@/lib/api'
import { cx } from '@/lib/cx'
import { unlockAudio } from '@/lib/musicLibrary'
import { formatCounts } from '@/lib/format'
import { groupByDay, groupByMonth, groupByPlace, type Section } from '@/lib/groups'
import { askConfirm, showAlert, showError } from '@/lib/dialog'
import { albumAddPath, albumPath, LIBRARY, personPath, RATED, type Route, type View } from '@/lib/views'
import { t } from '@/i18n'
import { EMBEDDED, setHostAvatar } from '@/lib/base'
import { squareImage } from '@/lib/squareImage'
import { canImport, importFolder, pickHostFolder } from '@/lib/nasImport'

const BUSY_DELAY = 300 // 批量操作超过这么久（毫秒）才把工具栏按钮变灰

// PhotosPage 显示一个分类（图库、最近添加、收藏、某个星级、某个相册）的照片，并负责上传。
// 给相册挑照片（route.picking）时显示整个图库，选好后点「添加」放进相册。
// 切换分类时这个组件不会重新创建，上传队列和进度都保留。
export default function PhotosPage({
  route,
  albums,
  active,
  navigate,
  onStats,
  onAlbumsChanged,
  people,
  onPeopleChanged,
  onCreateAlbum,
  onEditAlbum,
  albumVersion,
  autoAddTo,
  onAutoAdded,
  uploadRef,
}: {
  route: Route
  albums: Album[]
  active: boolean // 当前是不是在看照片页（在设置页时为 false），拖文件进窗口只在这时上传
  navigate: (to: string) => void
  onStats: (stats: AssetStats) => void
  onAlbumsChanged: () => void // 往相册里加减了照片，刷新左侧的数量和封面
  people: Person[]
  onPeopleChanged: () => void // 把照片从某个人移出、移到别人后，刷新人物列表
  onCreateAlbum: (assetIds: string[]) => void
  onEditAlbum: (album: Album) => void // 改相册的名字、智能相册的条件
  albumVersion: number // 改了智能相册的条件后变化，重新加载照片
  autoAddTo: string | null // 刚建好的相册，打开时自动弹出「添加照片」
  onAutoAdded: () => void
  uploadRef: RefObject<((files: FileList | File[]) => void) | null> // 把「加进上传队列」交给左边菜单的上传按钮
}) {
  const { view, album, person, picking, tab } = route
  const range = useDateRange(view.path + (picking ? ':pick' : ''))
  const grouped = view.layout === 'days'
  // 排序菜单选的（记在浏览器里，各分类通用）。只用在按时间排成一整片的分类上；按日子分组的（最近添加、
  // 已隐藏、最近删除、回忆）有自己的顺序
  const [sortKey, setSortKey] = usePersisted<string>('wanmory.sort', (raw) => raw ?? '')
  // 「收藏」单独记：可以按收藏日期（代替添加日期），默认就是收藏日期、最近收藏的在前
  const [favSortKey, setFavSortKey] = usePersisted<string>('wanmory.sort.favorites', (raw) => raw ?? '')
  const favorites = !!view.filter.favorite && !view.filter.rating && !view.filter.q
  const sortOptions: SortBy[] = favorites ? ['favorited', 'taken'] : ['taken', 'added']
  const defaultSort: SortChoice = favorites ? FAVORITES_SORT : DEFAULT_SORT
  const saved = parseSort(favorites ? favSortKey : sortKey, defaultSort)
  const sort = sortOptions.includes(saved.by) ? saved : defaultSort
  const saveSort = (s: SortChoice) => (favorites ? setFavSortKey : setSortKey)(`${s.by}-${s.dir}`)
  const sortable = !grouped
  // 不是按拍摄时间新的在前时，要告诉服务器怎么排（这时也不显示按日期跳的时间轴）
  const sorted = sortable && (sort.by !== DEFAULT_SORT.by || sort.dir !== DEFAULT_SORT.dir)
  // 筛选菜单勾的类型（照片、视频、动图，可以多选；空的是全部）。换到别的分类时清掉，免得忘了还筛着
  // 按时间排成一片的分类都能筛；那年今天的回忆按日子分组，也能筛（图库里选了成员，回忆也只算他的）
  const filterable = sortable || view.path.startsWith('/memory/')
  // 从足迹点进的城市、地图范围（/places/…）和足迹共用筛选（见 lib/footprintFilter），改了也改回足迹
  const fromPlaces = view.path.startsWith('/places/')
  const [kinds, setKindsState] = useState<MediaKind[]>(() => (fromPlaces ? getFootprintFilter().kinds : []))
  // 筛选菜单选的「成员」（谁传的，可以多选；空的是所有人）
  const [uploaders, setUploadersState] = useState<string[]>(() => (fromPlaces ? getFootprintFilter().uploaders : []))
  // 「星级」页顶上选的几个星级，空的是全部；换到别的分类时清掉
  const rated = view.path === RATED.path
  const [stars, setStars] = useState<number[]>([])
  const baseFilter = useMemo<Filter>(
    () => (rated && stars.length ? { ...view.filter, ratings: stars } : view.filter),
    [view.filter, rated, stars],
  )
  const setKinds = (v: MediaKind[]) => {
    setKindsState(v)
    if (fromPlaces) setFootprintFilter({ kinds: v })
  }
  const setUploaders = (v: string[]) => {
    setUploadersState(v)
    if (fromPlaces) setFootprintFilter({ uploaders: v })
  }
  // 换到别的分类时清掉，免得忘了还筛着；从图库点进那年今天的回忆、再回来时留着（回忆是按筛选找的）
  const lastPath = useRef(view.path)
  useEffect(() => {
    if (lastPath.current === view.path) return
    const keep = (p: string) => p === LIBRARY.path || p.startsWith('/memory/')
    if (view.path.startsWith('/places/')) {
      const f = getFootprintFilter()
      setKindsState(f.kinds)
      setUploadersState(f.uploaders)
    } else if (!(keep(lastPath.current) && keep(view.path))) {
      setKindsState([])
      setUploadersState([])
    }
    setStars([])
    lastPath.current = view.path
  }, [view.path])
  const filter = useMemo<Filter>(() => {
    const f: Filter = range.value ? { ...baseFilter, from: range.value.from, to: range.value.to } : { ...baseFilter }
    if (filterable && !picking && kinds.length) f.kinds = kinds
    if (filterable && !picking && uploaders.length) f.uploaders = uploaders
    if (picking) f.notAlbum = picking.id // 给相册挑照片：已经在相册里的不再列出来
    // 自己的私有相册、人物页、足迹里，自己隐藏了的照样显示
    if ((album?.private && album.owner === getCurrentUserId()) || f.person || f.city || f.near) f.myHidden = true
    if (sorted) {
      f.sort = sort.by
      if (sort.dir === 'asc') f.dir = 'asc'
    }
    return f
  }, [baseFilter, range.value, filterable, picking, kinds, uploaders, sorted, sort.by, sort.dir, album])

  // 数据：照片列表、上传、统计
  const timeline = useTimeline(filter)
  const refreshRef = useRef<() => Promise<void>>(async () => {})
  // 在「风景」这些分类里传完：照片已经归进这个分类，但分类是服务器筛的，增量刷新不会把新照片放进网格，整页重新拿一次
  const tagRef = useRef(filter.tag)
  tagRef.current = filter.tag
  const reloadRef = useRef<() => Promise<void>>(async () => {})
  const uploads = useUploadQueue(() =>
    tagRef.current ? Promise.all([reloadRef.current(), refreshRef.current()]).then(() => {}) : refreshRef.current(),
  )
  const status = useLibraryStatus({ filter, busy: uploads.busy, refreshChanges: timeline.refreshChanges, onStats })
  useEffect(() => {
    refreshRef.current = status.refresh
  }, [status.refresh])
  // 智能相册的条件改了：照片和概要重新加载（第一次渲染时不用）
  const { reload } = timeline
  reloadRef.current = reload
  const firstVersion = useRef(albumVersion)
  useEffect(() => {
    if (albumVersion === firstVersion.current) return
    void reload()
    void refreshRef.current()
  }, [albumVersion, reload])

  // 布局：网格尺寸、看得见的范围、时间线
  const toolbarRef = useRef<HTMLDivElement>(null)
  const gridRef = useRef<HTMLDivElement>(null)
  const sentinelRef = useRef<HTMLDivElement>(null)
  const { width } = useElementSize(gridRef)
  const { height: toolbarHeight } = useElementSize(toolbarRef)
  const layout = useGridLayout(width)
  const gridHandle = useRef<GridHandle>(null)
  const [visible, setVisible] = useState<VisibleRange | null>(null)
  // 日历和右边的时间线：按日子分组的分类（回忆、相册里一段段的）不要，「最近添加」要（按上传的日子分）
  const byUploadDay = view.filter.view === 'recent'
  const dated = !grouped || byUploadDay
  // 右边的时间线和照片的排序一致：按添加日期排就按上传的月份，从旧到新排时时间线也倒过来（见下面 months）
  const showScrubber = dated && !range.value && !view.byPlace
  // 按城市分组的（足迹里点开的地方）：一次全拿下来，不然往下滚加载出来的照片会插进上面已经有的城市里，页面跳来跳去
  const { hasMore, loadingMore, loadMore } = timeline
  useEffect(() => {
    if (view.byPlace && hasMore && !loadingMore) void loadMore(5000)
  }, [view.byPlace, hasMore, loadingMore, loadMore])
  const viewMenus = !picking && (
    <>
      {sortable && <SortMenu value={sort} options={sortOptions} defaultValue={defaultSort} onChange={saveSort} />}
      {filterable && <FilterMenu value={kinds} onChange={setKinds} uploaders={uploaders} onUploaders={setUploaders} />}
    </>
  )
  const monthFilter = useMemo<Filter>(
    () => (sorted ? { ...baseFilter, sort: sort.by } : baseFilter),
    [baseFilter, sorted, sort.by],
  )
  const version = status.stats?.total ?? 0
  const monthCounts = useMonthCounts(monthFilter, showScrubber && !byUploadDay, version, 'month')
  // 照片都在同一个月里（例如按添加日期排，而照片是一次传上来的）时，只有一个月的时间线没法拖，改成按天分
  const byDay = byUploadDay || monthCounts.length === 1
  const dayCounts = useMonthCounts(monthFilter, showScrubber && byDay, version, 'day')
  const counts = byDay ? dayCounts : monthCounts
  // 服务器给的是从新到旧；照片从旧到新排时倒过来，时间线上的位置才对得上
  const months = useMemo(
    () => (sorted && sort.dir === 'asc' ? [...counts].reverse() : counts),
    [counts, sorted, sort.dir],
  )

  useInfiniteScroll(sentinelRef, {
    enabled: timeline.hasMore,
    count: timeline.assets.length,
    loadMore: timeline.loadMore,
  })

  // 时间线拖动时直接滚到那个位置（已经加载的部分），位置带小数，页面连续地移动
  const scrubTo = useCallback((position: number) => gridHandle.current?.scrollToPosition(position), [])
  // 时间线跳到第 index 张：还没加载到那里的先加载，等网格画出来再滚过去
  const { ensureLoaded, applyChanges } = timeline
  const jumpTo = useCallback(
    async (index: number) => {
      await ensureLoaded(index + 1)
      await nextPaint()
      gridHandle.current?.scrollToPosition(index)
    },
    [ensureLoaded],
  )

  // 交互：悬停信息卡、拖放上传、收藏和星级
  // 照片信息卡：在照片的「更多」菜单里点「照片信息」时出现，点哪里、滚动或按 Esc 都收起
  const [info, setInfo] = useState<InfoTarget>(null)
  const hideInfo = useCallback(() => setInfo(null), [])
  useDismissInfo(info !== null, hideInfo)
  // 在相册里上传（按钮或拖进窗口）的，传完直接放进这个相册
  const synced = !!album && isSynced(album) // 按条件自动同步的智能相册，不能手动加减照片
  const uploadAlbum = album && !synced ? album.id : undefined
  // 在「收藏」「几星」「风景」这些分类里上传的，传完标上收藏、星级，归进这个分类，留在这一页里看得到
  const uploadFavorite = route.view.filter.favorite === true
  const uploadRating = route.view.filter.rating ?? (stars.length === 1 ? stars[0] : undefined)
  const uploadTag = route.view.filter.tag
  const addFiles = useCallback(
    (files: FileList | File[]) =>
      uploads.queue.add(Array.from(files), {
        album: uploadAlbum,
        favorite: uploadFavorite,
        rating: uploadRating,
        tag: uploadTag,
      }),
    [uploads.queue, uploadAlbum, uploadFavorite, uploadRating, uploadTag],
  )
  useEffect(() => {
    uploadRef.current = addFiles
  }, [uploadRef, addFiles])
  const [viewing, setViewing] = useState<string | null>(null) // 大图查看器是从哪张打开的
  const [viewerList, setViewerList] = useState<Asset[] | null>(null) // 从精选轮播打开时只在精选里前后翻，不然是网格里的照片
  const viewerCurrent = useRef<string | null>(null) // 查看器里现在看的是哪张
  const setViewerCurrent = useCallback((id: string) => {
    viewerCurrent.current = id
  }, [])
  const { user, updateUser, guest } = useCurrentUser() // guest：访客只能浏览，不能选、上传、改
  const dragging = useFileDrop(active && !viewing && !guest, addFiles)
  // 内嵌进 YesNAS 时没有上传按钮，图库和相册空着时说明可以拖进来（按日期、筛选找不到照片时不说）
  const canDropHere =
    EMBEDDED &&
    !guest &&
    !picking &&
    !range.value &&
    !filter.kinds &&
    !filter.uploaders &&
    !rated &&
    (view.path === '/' || !!uploadAlbum)
  const { refresh } = status
  const onChanged = useCallback(
    (asset: Asset) => {
      applyChanges([asset])
      void refresh() // 左侧的收藏数、星级数和标题下的概要也跟着变
    },
    [applyChanges, refresh],
  )

  // 多选和选中后的批量操作
  const selection = useSelection(timeline.assets, JSON.stringify(filter) + (picking?.id ?? ''))
  useSelectionKeys(selection.clear, selection.selectAll)
  useClearOnBlankClick(active, selection.clear)
  const toast = useToast()
  // 「设为我的头像」：照片（有缩略图、没删的）的「更多」菜单里，选中一张时和大图查看器里都有
  const avatarItem = (asset: Asset) =>
    asset.type === 'image' && asset.has_thumbnail && !asset.deleted_at
      ? (close: () => void) => (
          <MenuItem
            icon={CircleUserRound}
            label={t('设为我的头像')}
            onClick={async () => {
              close()
              try {
                if (EMBEDDED) await setHostAvatar(await squareImage(thumbnailUrl(asset)))
                const { user } = await setAvatar(asset.id)
                updateUser(user)
                toast.show(t('头像换好了'))
              } catch (e) {
                toast.show(t('头像没有换成功：{v0}', { v0: e instanceof Error ? e.message : e }))
              }
            }}
          />
        )
      : undefined
  const [saving, setSaving] = useState(false)
  // run 执行一个批量操作：失败弹出提示，返回成功没有。超过 BUSY_DELAY 还没做完时按钮才变灰、不能点，
  // 标星、收藏这种一下就好的操作，工具栏不会闪一下
  const run = async (action: () => Promise<void>) => {
    const busy = window.setTimeout(() => setSaving(true), BUSY_DELAY)
    try {
      await action()
      return true
    } catch (e) {
      showError(t('操作没有成功'), e)
      return false
    } finally {
      window.clearTimeout(busy)
      setSaving(false)
    }
  }
  // 下面这些操作选中的照片，大图查看器里操作当前那一张
  const selectedIds = () => [...selection.selected]
  const applyTo = (ids: string[], patch: AssetPatch) =>
    run(async () => {
      // 放进最近删除、隐藏：照片先在页面上淡出消失（和永久删除一样），请求同时在后台发，淡出完再把列表更新
      const request = updateAssets(ids, patch)
      if (patch.deleted !== undefined || patch.hidden !== undefined) {
        setLeaving(new Set(ids))
        await Promise.all([request.catch(() => undefined), new Promise((r) => window.setTimeout(r, 220))])
        setLeaving(undefined)
      }
      applyChanges(await request) // 删除、隐藏了的从列表里拿掉，选中的也跟着拿掉
      void refresh()
      const n = ids.length
      if (patch.deleted === true) toast.show(t('已删除 {n} 项，可以在最近删除里恢复', { n }))
      else if (patch.deleted === false) toast.show(t('已恢复 {n} 项', { n }))
      else if (patch.hidden === true) toast.show(t('已隐藏 {n} 项', { n }))
      else if (patch.hidden === false) toast.show(t('已取消隐藏 {n} 项', { n }))
    })
  // 从文件导入（内嵌进 YesNAS）：YesNAS 弹出选文件夹的窗口、检查权限、在后台导入；这里发指令，
  // 之后隔一阵刷新几次，导进来的照片陆续显示出来
  const [nasImport, setNasImport] = useState(false)
  useEffect(() => {
    if (EMBEDDED) void canImport().then(setNasImport)
  }, [])
  const importFromNas = async (target: Album) => {
    const path = await pickHostFolder(t('选择要导入的文件夹'))
    if (!path) return
    try {
      await importFolder(target.id, path)
    } catch (e) {
      showError(t('导入没有成功'), e)
      return
    }
    toast.show(t('已开始导入，可在后台任务中查看进度。'))
    // 导进来一张就显示一张：每隔几秒取一次新的，一分钟都没有新增了（导完了）就停，最多看半个小时
    window.clearTimeout(importPoll.current)
    const started = Date.now()
    let seen = countRef.current
    let lastGrowth = started
    const tick = async () => {
      await refreshRef.current()
      onAlbumsChanged()
      if (countRef.current !== seen) {
        seen = countRef.current
        lastGrowth = Date.now()
      }
      if (Date.now() - lastGrowth < 60_000 && Date.now() - started < 30 * 60_000)
        importPoll.current = window.setTimeout(() => void tick(), 2500)
    }
    importPoll.current = window.setTimeout(() => void tick(), 1500)
  }
  const importPoll = useRef(0)
  useEffect(() => () => window.clearTimeout(importPoll.current), [])
  const countRef = useRef(0)
  countRef.current = timeline.assets.length
  const addTo = (target: Album, ids: string[]) =>
    run(async () => {
      await addToAlbum(target.id, ids)
      toast.show(t('已添加到{name}', { name: target.name }))
      onAlbumsChanged()
    })
  const removeFrom = (target: Album, ids: string[]) =>
    run(async () => {
      await removeFromAlbum(target.id, ids)
      if (target.id === album?.id) timeline.removeIds(ids) // 正在看这个相册，照片从列表里拿掉
      onAlbumsChanged()
      void refresh()
    })
  const removeFromCurrentAlbum = (ids: string[]) => album && removeFrom(album, ids)

  // 批量调整拍摄时间、修改位置（「更多」菜单里，见 BatchEditDialog）
  const [batchEdit, setBatchEdit] = useState<'date' | 'location' | null>(null)
  // 看某个人的照片时，把选中照片里他的脸移出（不是他）或者移到别人，这些照片从当前列表里拿掉
  const moveToPerson = (ids: string[], target: MoveTarget) =>
    person &&
    run(async () => {
      const res = await moveFaces(person.id, ids, target)
      timeline.removeIds(ids)
      onPeopleChanged()
      void refresh()
      const to = target && 'person' in target ? people.find((p) => p.id === target.person) : null
      toast.show(
        target === null
          ? t('已从{v0}移除 {length} 张', { v0: person.name || t('这个人'), length: ids.length })
          : to
            ? t('已移到{v0}', { v0: to.name || t('未命名的人') })
            : t('已移到一个新的人物（{moved} 张脸）', { moved: res.moved }),
      )
    })
  // 「最近删除」里永久删除：选中的几张（ids），或者不传就是全部。原始文件也从磁盘上删掉
  // 点了删除：照片先在页面上淡出消失，数据库和磁盘上的文件在后台删（成千上万张时要十几秒，不让人等着）；
  // 后台删失败了再提示，并把列表重新加载回来
  const [leaving, setLeaving] = useState<ReadonlySet<string> | undefined>()
  const purge = async (ids?: string[], originals?: boolean) => {
    // 来自照片来源、并且能写的文件夹里的照片：问一句要不要连原文件一起删（默认只从相册里去掉，原文件留着）。
    // 内嵌进 YesNAS 时在确认框里用一个复选框问过了（见 DeleteButton），originals 是他的选择
    let withOriginals = originals ?? false
    if (originals === undefined)
      try {
        const p = await purgePreview(ids)
        if (p.deletable > 0)
          withOriginals = await askConfirm(t('同时删除原文件？'), {
            message:
              t(
                '其中 {n} 张来自你添加的文件夹。选「同时删除」会把这些原文件从磁盘上删掉，不能恢复；选「只从相册删除」，原文件留在文件夹里。',
                { n: p.deletable },
              ) +
              (p.others > 0
                ? ' ' + t('还有 {m} 位成员也添加了这个文件夹，他们的相册里这些照片也会找不到原文件。', { m: p.others })
                : ''),
            confirmLabel: t('同时删除'),
            cancelLabel: t('只从相册删除'),
            danger: true,
          })
      } catch {
        /* 问不到就只从相册里删，原文件留着 */
      }
    const gone = ids ?? timeline.assets.map((a) => a.id)
    setLeaving(new Set(gone))
    await new Promise((r) => window.setTimeout(r, 220))
    timeline.removeIds(gone)
    setLeaving(undefined)
    void (async () => {
      try {
        const res = await purgeAssets(ids, withOriginals)
        if (!ids) await timeline.reload() // 「全部永久删除」：连没加载出来的也删了，重新看一遍
        void refresh()
        if (res.failed_files > 0)
          toast.show(
            t('已永久删除 {deleted} 项，有 {failed_files} 个文件没能从磁盘上删掉', {
              deleted: res.deleted,
              failed_files: res.failed_files,
            }),
          )
      } catch (e) {
        showError(t('操作没有成功'), e)
        await timeline.reload()
        void refresh()
      }
    })()
  }
  // 按数字键 1–5 标星、0 清除：大图查看器开着时标当前那张，不然标选中的几张，标完弹一个提示
  const rateByKey = (rating: number) => {
    const ids = viewing ? [viewerCurrent.current ?? viewing] : selectedIds()
    if (!ids.length || picking || scopeOf(filter) === 'deleted') return
    void applyTo(ids, { rating }).then(
      (ok) =>
        ok &&
        toast.show(
          (rating ? `${'★'.repeat(rating)}${'☆'.repeat(5 - rating)}` : t('已清除星级')) +
            (ids.length > 1 ? t(' · {length} 张', { length: ids.length }) : ''),
        ),
    )
  }
  useRatingKeys(rateByKey, !!viewing)
  // 挑选模式：把选中的放进相册，回到相册
  const addPicked = () =>
    picking &&
    run(async () => {
      await addToAlbum(picking.id, selectedIds())
      onAlbumsChanged()
      navigate(albumPath(picking.id))
    })
  const selecting = selection.selectedAssets.length > 0

  // 按日子分组的分类（最近添加、已隐藏、最近删除、回忆）按日子分；按拍摄时间排成一片的（图库、收藏、相册、人物……）按月分，
  // 每个月上面一行「2026年11月」，按排序菜单选的时间分（拍摄、添加、收藏日期）
  const byMonth = !grouped
  // 足迹里点开的地方按城市分
  const placeSections = useMemo(
    () => (view.byPlace ? groupByPlace(timeline.assets) : null),
    [view.byPlace, timeline.assets],
  )
  // 右边的时间线这时写城市：每个城市一段
  const places = useMemo(
    () => placeSections?.map((s) => ({ key: s.key, label: s.title ?? '', count: s.assets.length })),
    [placeSections],
  )
  const sections: Section[] = useMemo(
    () =>
      placeSections ??
      (grouped && view.dayOf
        ? groupByDay(timeline.assets, view.dayOf)
        : byMonth
          ? groupByMonth(timeline.assets, sort.by)
          : [{ key: 'all', assets: timeline.assets }]),
    [placeSections, grouped, byMonth, view.dayOf, timeline.assets, sort.by],
  )
  const empty = timeline.loaded && timeline.assets.length === 0
  const total = status.summary ? status.summary.photos + status.summary.videos : timeline.assets.length

  // 大图查看器：按网格里的顺序前后翻；关闭时停在的那张要是不在窗口里，网格滚过去
  const ordered = useMemo(() => sections.flatMap((s) => s.assets), [sections])
  const openViewer = useCallback((asset: Asset, list: Asset[] | null = null) => {
    viewerCurrent.current = asset.id
    setViewerList(list)
    setViewing(asset.id)
  }, [])
  const closeViewer = useCallback(
    (lastId: string | null) => {
      setViewing(null)
      const i = lastId ? ordered.findIndex((a) => a.id === lastId) : -1
      if (i >= 0 && visible && (i < visible.first || i > visible.last))
        requestAnimationFrame(() => gridHandle.current?.scrollToPosition(i))
    },
    [ordered, visible],
  )
  const loadViewerMore = useCallback((count: number) => void ensureLoaded(count), [ensureLoaded])

  // 工具栏上的播放和信息，和大图查看器顶栏上的一样。
  // 播放：选了几张就只放这几张，选了一张从它开始往后放，没选就从头放整个分类
  const [slideshow, setSlideshow] = useState<{ only: Asset[] | null; start: number } | null>(null)
  const playSlideshow = () => {
    unlockAudio() // 必须在这次点击里同步解锁声音，见 PhotoViewer
    const chosen = selection.selectedAssets
    if (chosen.length > 1) setSlideshow({ only: chosen, start: 0 })
    else
      setSlideshow({ only: null, start: Math.max(0, chosen[0] ? ordered.findIndex((a) => a.id === chosen[0].id) : 0) })
  }
  // 信息：只选了一张时在右边打开信息栏，换选别的照片时跟着换，选的不是一张就收起
  const [infoOpen, setInfoOpen] = useState(false)
  // 取消选择（点 ×、按 Esc、点空白处）时信息栏也一起收起，下次选中照片不会自己弹出来
  useEffect(() => {
    if (!selecting) setInfoOpen(false)
  }, [selecting])
  const infoAsset = selection.selectedAssets.length === 1 ? selection.selectedAssets[0] : null
  const infoShown = infoOpen && !!infoAsset && !viewing
  // 播放按钮一进页面就在（照片还没加载出来时点不了），不等照片出来才冒出来把旁边的按钮挤走
  const showPlay = !picking && filter.view !== 'deleted'
  const canPlay = showPlay && ordered.length > 0

  // 相册顶上的横幅：问服务器挑一张（好看、人脸清楚又放得进横幅，见 server 的 assets/hero.go）。
  // 每次进到这个相册、相册里的照片数量变了（加了、移出、删了、隐藏了）都重新挑一次，用上新加的照片，
  // 也不会留着已经不在相册里的那张；往下滚加载更多时数量不变，横幅不动。
  // 重新挑的时候先留着旧的那张，新的到了再换，不会闪一下没了
  const [hero, setHero] = useState<{ album: string; pick: AlbumHeroPick } | null>(null)
  const [visit, setVisit] = useState(0)
  const albumId = album?.id
  const albumCount = album?.count ?? 0
  useEffect(() => {
    if (active && albumId) setVisit((v) => v + 1)
  }, [active, albumId])
  const heroKey = albumId && albumCount > 0 ? `${albumId}|${albumCount}|${visit}` : null
  useEffect(() => {
    if (EMBEDDED || !albumId || !heroKey) return
    let stale = false
    albumHero(albumId)
      .then((pick) => !stale && setHero({ album: albumId, pick }))
      .catch((e) => console.error(e)) // 挑不出来就留着原来的（或不放横幅），标题照常显示
    return () => {
      stale = true
    }
  }, [albumId, heroKey])
  // 选了日期时看的是其中一段，标题是那段时间，不放横幅；相册空了也不放
  const heroPick =
    album && albumCount > 0 && !picking && !range.value && hero?.album === album.id && hero.pick.asset
      ? { ...hero.pick, asset: hero.pick.asset }
      : null

  const onLibrary = view.path === LIBRARY.path && !picking && !range.value
  // 内嵌进 YesNAS 时相册顶上是小封面、名字和按钮那一行（AlbumHead），不放大横幅
  const albumHead = EMBEDDED && album && !picking && !range.value ? album : null
  const personHead = EMBEDDED && !!person && tab === 'photos'
  const summaryText = status.summary ? pageSubtitle(view, status.summary) : ''
  const playButton = (
    <PlayButton
      label={t('幻灯片播放')}
      text={EMBEDDED ? t('播放回忆') : undefined}
      disabled={!canPlay}
      onClick={playSlideshow}
    />
  )
  const filtered = !!(filter.kinds || filter.uploaders || stars.length) // 用了工具栏上的筛选
  // 内嵌时这一页本来就是空的（不是筛没了）：日历、排序、显示大小、播放都没用，不放
  const bare = EMBEDDED && empty && !picking && !filtered && !range.value
  // 触屏上没法拖，不写
  const dropHint = (
    <span className="pointer-coarse:hidden">
      {t('可拖动照片或文件夹进行上传')}
      <span className="mt-1 block text-caption">{t('支持 JPG、PNG、HEIC、WebP、MP4、MOV 等')}</span>
    </span>
  )
  const toolMenus = (
    <>
      {dated && <DatePicker filter={baseFilter} selected={range.value} onSelect={range.set} />}
      {viewMenus}
    </>
  )
  const addButton = album && (
    <AddPhotosButton
      autoOpen={autoAddTo === album.id}
      onAutoOpened={onAutoAdded}
      onPickFromLibrary={() => navigate(albumAddPath(album.id))}
      onFiles={addFiles}
      onImportFolder={nasImport ? () => void importFromNas(album) : undefined}
    />
  )

  return (
    <div
      // 时间线从固定栏下面开始；相册、人物顶上还有头像和按钮那一块，整条再往下挪，不压着按钮
      style={
        {
          '--toolbar-height': `${toolbarHeight + 8}px`,
          '--head-height': albumHead || personHead ? `${HEAD_HEIGHT}px` : undefined,
        } as React.CSSProperties
      }
      // 信息栏开着时网格和工具栏让出右边，按钮不被挡住
      className={cx(infoShown && 'md:pr-90')}
    >
      <PhotoToolbar
        ref={toolbarRef}
        layout={layout}
        title={picking ? t('添加到「{name}」', { name: picking.name }) : pageTitle(view, range.value)}
        // 相册名和数量写在横幅上
        empty={(filter.view === 'deleted' && total === 0) || bare}
        hideTitle={!!heroPick || !!albumHead}
        subtitle={picking ? t('点选或拖框选择照片') : albumHead ? '' : summaryText}
        // 人物的照片：标题的位置换成头像、名字、统计和四个标签
        hero={
          person &&
          tab === 'photos' &&
          (personHead ? (
            <PersonHead
              person={person}
              people={people}
              tab="photos"
              action={canPlay && playButton}
              tools={<ViewTools layout={layout} menus={toolMenus} />}
              navigate={navigate}
              onChanged={onPeopleChanged}
            />
          ) : (
            <PersonHero person={person} tab="photos" navigate={navigate} onChanged={onPeopleChanged} />
          ))
        }
        plain={!!albumHead || personHead}
        menus={albumHead || personHead ? undefined : toolMenus}
        search={!picking && <SearchBox query={route.search} people={people} navigate={navigate} />}
        beside={rated && <StarFilter value={stars} onChange={setStars} className="hidden md:flex" />}
        titleAction={
          <>
            {range.value && (
              <button
                type="button"
                onClick={() => range.set(null)}
                className="shrink-0 text-body text-accent hover:underline"
              >
                {t('显示全部')}
              </button>
            )}
          </>
        }
        tools={
          // 图库的两张横幅上各有 ▶，这里不再放一个
          showPlay && !selecting && !albumHead && !personHead && !(EMBEDDED && onLibrary) && playButton
        }
        actions={
          !guest && picking ? (
            <PickActions
              count={selection.selectedAssets.length}
              busy={saving}
              onCancel={() => navigate(albumPath(picking.id))}
              onAdd={addPicked}
            />
          ) : synced || albumHead || personHead ? null : album ? (
            addButton
          ) : filter.view === 'deleted' ? (
            total > 0 && (
              <DeleteButton
                assets={timeline.assets.slice(0, 3)}
                total={total}
                permanent
                label={t('全部永久删除')}
                disabled={saving}
                onConfirm={(originals) => purge(undefined, originals)}
              />
            )
          ) : EMBEDDED && (filter.view === 'hidden' || route.back) ? null : (
            // 宽屏上上传在左边菜单顶上，这里只给窄屏留一个；传上来的照片不会是隐藏的，「已隐藏」里不放。
            // 内嵌时地点、回忆这些带「返回」的页面也不放，窄屏上标题才有地方
            <span className="flex items-center gap-2 md:hidden">
              <UploadButton onFiles={addFiles} />
            </span>
          )
        }
        aside={picking && selecting && <SelectionCount assets={selection.selectedAssets} />}
      />

      {selecting && !picking && !guest && (
        // 选中后操作栏浮在底部中间，不占顶上的工具栏
        <SelectionBar count={selection.selectedAssets.length} onClear={selection.clear}>
          {canPlay && <ToolbarButton icon={Play} label={t('播放选中的')} onClick={playSlideshow} />}
          {scopeOf(filter) !== 'deleted' && (
            <ToolbarButton
              icon={Info}
              label={infoAsset ? t('信息') : t('信息（只选一张时）')}
              pressed={infoOpen && !!infoAsset}
              disabled={!infoAsset}
              onClick={() => setInfoOpen((o) => !o)}
            />
          )}
          <SelectionActions
            assets={selection.selectedAssets}
            scope={scopeOf(filter)}
            busy={saving}
            albums={albums}
            album={album}
            onApply={(patch) => applyTo(selectedIds(), patch)}
            onDownload={() => downloadAssets(selectedIds())}
            onAddToAlbum={(target) => addTo(target, selectedIds())}
            onCreateAlbum={() => onCreateAlbum(selectedIds())}
            onRemoveFromAlbum={() => removeFromCurrentAlbum(selectedIds())}
            onPurge={(originals) => purge(selectedIds(), originals)}
            person={person}
            people={people}
            onMovePerson={(target) => moveToPerson(selectedIds(), target)}
            onEditDate={scopeOf(filter) === 'deleted' ? undefined : () => setBatchEdit('date')}
            onEditLocation={scopeOf(filter) === 'deleted' ? undefined : () => setBatchEdit('location')}
            menuExtra={selection.selectedAssets.length === 1 ? avatarItem(selection.selectedAssets[0]) : undefined}
          />
        </SelectionBar>
      )}
      {/* 手机上顶栏放不下，单独一行 */}
      {rated && <StarFilter value={stars} onChange={setStars} className="mt-4 flex md:hidden" />}
      {onLibrary && (
        // 独立的相册里两块上下排；内嵌进 YesNAS 时并排
        <div className={cx(EMBEDDED && BANNER_ROW)}>
          <HighlightsCarousel
            filter={{ kinds: filter.kinds, uploaders: filter.uploaders }}
            onOpen={(list, i) => openViewer(list[i], list)}
            onPlay={() => {
              unlockAudio() // 必须在这次点击里同步解锁声音，见 PhotoViewer
              highlights({ kinds: filter.kinds, uploaders: filter.uploaders }, 100, true).then(
                (list) => list.length > 0 && setSlideshow({ only: list, start: 0 }),
                (e) => showError(t('没有读到精选照片'), e),
              )
            }}
          />
          <MemoriesStrip
            navigate={navigate}
            filter={{ kinds: filter.kinds, uploaders: filter.uploaders }}
            onPlay={(memory) => {
              unlockAudio()
              const days = { from: memory.from.toISOString(), to: memory.to.toISOString(), dated: true }
              listAssets({ kinds: filter.kinds, uploaders: filter.uploaders, ...days }, null).then(
                // 从早到晚放
                ({ items }) => items.length > 0 && setSlideshow({ only: items.reverse(), start: 0 }),
                (e) => showError(t('没有读到照片'), e),
              )
            }}
          />
        </div>
      )}
      {albumHead && (
        <AlbumHead album={albumHead} summary={summaryText}>
          {canPlay && playButton}
          {!guest && !synced && addButton}
        </AlbumHead>
      )}
      {/* 和第一个月份同一行，靠右；没有照片（筛没了）时自己占一行 */}
      {albumHead && (album!.count > 0 || ordered.length > 0) && (
        <div className={cx('relative z-32 mt-5.5 -mr-1 flex justify-end', !empty && '-mb-5.5 h-0')}>
          <ViewTools layout={layout} menus={toolMenus} />
        </div>
      )}
      {album && heroPick && <AlbumHero album={album} pick={heroPick} summary={summaryText} />}
      {view.filter.near && view.path.startsWith('/places/') && (
        <AreaFootprint key={view.path} box={view.filter.near} city={view.filter.city} country={view.filter.country} navigate={navigate} />
      )}
      {timeline.error && <p className="mt-6 text-body text-danger">{timeline.error}</p>}
      {empty && EMBEDDED && !picking && (
        <EmptyPhotos
          view={view}
          range={range.value?.label}
          filtered={filtered}
          smart={synced}
          guest={guest}
          hint={canDropHere && dropHint}
          navigate={navigate}
          onShowAll={() => range.set(null)}
          onClearFilter={() => {
            setKinds([])
            setUploaders([])
            setStars([])
          }}
          onEditRules={album && canManageAlbum(album, user) ? () => onEditAlbum(album) : undefined}
        />
      )}
      {empty && (!EMBEDDED || picking) && (
        <EmptyState
          icon={
            range.value ? CalendarX : picking || filter.kinds || filter.uploaders || stars.length ? SearchX : Images
          }
          title={
            range.value
              ? t('{label}没有照片', { label: range.value.label })
              : picking
                ? t('没有可以添加的照片')
                : filter.kinds || filter.uploaders || stars.length
                  ? t('没有符合筛选条件的照片')
                  : EMBEDDED || album
                    ? t('还没有照片')
                    : view.empty
          }
          hint={
            picking && !range.value && !(filter.kinds || filter.uploaders)
              ? t('已经在相册里的不列出来；别人分享给你的照片放不进共享相册，也不列出来。')
              : canDropHere && dropHint
          }
        />
      )}

      <PhotoGrid
        ref={gridRef}
        handle={gridHandle}
        stickyHeader={toolbarRef}
        sections={sections}
        layout={layout}
        // 人物、相册里拼贴排版，好看的放大；挑照片放进相册时还是整齐的
        mosaic={!picking && !!(view.filter.person || view.filter.album)}
        collage={!!albumHead && !timeline.hasMore && timeline.assets.length <= COLLAGE_PHOTOS}
        markHidden={view.filter.view !== 'hidden'}
        selected={selection.selected}
        leaving={leaving}
        onVisibleChange={setVisible}
        // 给相册挑照片时单击是选上 / 取消，不打开大图
        onOpen={
          picking ? (asset) => selection.click(asset, { toggle: true, range: false }) : (asset) => openViewer(asset)
        }
        onInfo={setInfo}
        onChanged={onChanged}
        onSelect={guest ? undefined : selection.click}
        onMarquee={guest ? undefined : selection.marquee}
        readOnly={guest}
      />
      <div ref={sentinelRef} aria-hidden="true" />
      {timeline.loadingMore && <p className="py-4 text-center text-body text-muted">{t('加载中…')}</p>}

      {places && (
        <TimelineScrubber
          months={[]}
          places={places}
          visible={visible}
          loaded={timeline.assets.length}
          onScrub={scrubTo}
          onJump={jumpTo}
        />
      )}
      {showScrubber && (
        <TimelineScrubber
          months={months}
          unit={byDay ? 'day' : 'month'}
          visible={visible}
          loaded={timeline.assets.length}
          onScrub={scrubTo}
          onJump={jumpTo}
        />
      )}
      {batchEdit && (
        <BatchEditDialog
          kind={batchEdit}
          assets={selection.selectedAssets}
          onSaved={(changed) => {
            applyChanges(changed)
            void refresh()
          }}
          onClose={() => setBatchEdit(null)}
        />
      )}
      {info && <PhotoInfoCard asset={info.asset} anchor={info.anchor} />}
      {dragging && <DropOverlay unsupported={dragging === 'other'} />}
      {infoShown && infoAsset && (
        // 浮在网格右边；点信息栏里面不取消选择
        <div data-keep-selection className="below-host fixed inset-y-0 right-0 z-36 flex">
          <PhotoInfoPanel
            key={infoAsset.id} // 换了一张就整个重来：地图、编辑框、滚动位置都不留上一张的
            asset={infoAsset}
            albums={albums}
            onChanged={onChanged}
            onOpenAlbum={(target) => navigate(albumPath(target.id))}
            onOpenPerson={(id) => navigate(personPath(id))}
            onRemoveFromAlbum={async (target) => void (await removeFrom(target, [infoAsset.id]))}
            onClose={() => setInfoOpen(false)}
          />
        </div>
      )}
      {slideshow &&
        createPortal(
          <Slideshow
            assets={slideshow.only ?? ordered}
            startIndex={slideshow.start}
            hasMore={!slideshow.only && timeline.hasMore}
            onLoadMore={slideshow.only ? () => {} : loadViewerMore}
            onClose={() => setSlideshow(null)}
          />,
          document.body,
        )}
      {viewing && (
        <PhotoViewer
          assets={viewerList ?? ordered}
          startId={viewing}
          total={viewerList ? viewerList.length : status.summary ? status.summary.photos + status.summary.videos : null}
          onLoadMore={viewerList ? () => {} : loadViewerMore}
          albums={albums}
          onChanged={onChanged}
          onOpenAlbum={(target) => {
            setViewing(null)
            navigate(albumPath(target.id))
          }}
          onOpenPerson={(id) => {
            setViewing(null)
            navigate(personPath(id))
          }}
          onRemoveFromAlbum={async (asset, target) => void (await removeFrom(target, [asset.id]))}
          onCurrent={setViewerCurrent}
          onClose={closeViewer}
          // 顶栏右边的按钮和选中照片后工具栏上的一样，操作当前这一张；删除、隐藏后查看器自动换到下一张
          actions={(asset, menuExtra) =>
            guest ? null : (
              <SelectionActions
                assets={[asset]}
                scope={scopeOf(filter)}
                busy={saving}
                albums={albums}
                album={album}
                onApply={(patch) => applyTo([asset.id], patch)}
                onDownload={() => downloadAssets([asset.id])}
                onAddToAlbum={(target) => addTo(target, [asset.id])}
                onCreateAlbum={() => onCreateAlbum([asset.id])}
                onRemoveFromAlbum={() => removeFromCurrentAlbum([asset.id])}
                onPurge={(originals) => purge([asset.id], originals)}
                person={person}
                people={people}
                onMovePerson={(target) => moveToPerson([asset.id], target)}
                menuExtra={(close) => (
                  <>
                    {menuExtra(close)}
                    {avatarItem(asset)?.(close)}
                  </>
                )}
              />
            )
          }
        />
      )}
    </div>
  )
}

// PickActions 是给相册挑照片时工具栏右边的「取消」和「添加 N 项」
function PickActions({
  count,
  busy,
  onCancel,
  onAdd,
}: {
  count: number
  busy: boolean
  onCancel: () => void
  onAdd: () => void
}) {
  return (
    <div className="flex items-center gap-2">
      <Button toolbar onClick={onCancel}>
        {t('取消')}
      </Button>
      <Button primary toolbar disabled={count === 0 || busy} onClick={onAdd}>
        {count > 0 ? t('添加 {count} 项', { count }) : t('添加')}
      </Button>
    </div>
  )
}

// useToast 是页面底部一闪而过的提示，例如「已添加到「旅行」」
// useToast：做完一件事的一句提示（「已添加到…」「已删除 3 项」），和出错提示一样显示在左下角，几秒后自己消失
function useToast() {
  return useMemo(() => ({ show: (text: string) => showAlert(text) }), [])
}

// useDateRange 是在日历里选的一段时间，换分类（key 变了）时自动清掉。
function useDateRange(key: string) {
  const [state, setState] = useState<{ key: string; value: DateRange | null }>({ key, value: null })
  const value = state.key === key ? state.value : null
  const set = useCallback((value: DateRange | null) => setState({ key, value }), [key])
  return { value, set }
}

// useRatingKeys：按 1–5 标星、0 清除。在输入框里、开着菜单或对话框（大图查看器本身除外）时不管
function useRatingKeys(rate: (rating: number) => void, viewing: boolean) {
  const rateRef = useRef(rate)
  useEffect(() => {
    rateRef.current = rate
  })
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!/^[0-5]$/.test(e.key) || e.metaKey || e.ctrlKey || e.altKey || e.repeat) return
      const target = e.target instanceof Element ? e.target : null
      if (target?.closest('input, textarea, select, [contenteditable]')) return
      const dialogs = document.querySelectorAll('[role="dialog"]').length
      if (document.querySelector('[role="menu"]') || dialogs > (viewing ? 1 : 0)) return
      rateRef.current(Number(e.key))
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [viewing])
}

// useSelectionKeys：Esc 取消选择，⌘A / Ctrl+A 全选已经加载的照片。在输入框里、或有菜单、对话框弹出时不管
function useSelectionKeys(clear: () => void, selectAll: () => void) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const target = e.target instanceof Element ? e.target : null
      if (
        target?.closest('input, textarea, [contenteditable]') ||
        document.querySelector('[role="menu"], [role="dialog"]')
      )
        return
      if (e.key === 'Escape') clear()
      else if (e.key === 'a' && (e.metaKey || e.ctrlKey)) {
        e.preventDefault()
        selectAll()
      }
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [clear, selectAll])
}

// useClearOnBlankClick：点页面上的空白处（照片之间的缝、完整比例模式下照片旁边的留边、工具栏的空白……）取消选择。
// 点到按钮、链接、输入框、菜单、对话框，或者标了 data-keep-selection 的区域（例如上传面板）时不取消
function useClearOnBlankClick(enabled: boolean, clear: () => void) {
  useEffect(() => {
    if (!enabled) return
    const onClick = (e: MouseEvent) => {
      if (e.button !== 0) return
      const target = e.target as Element
      if (
        target.closest(
          'button, a, input, textarea, select, label, [role="menu"], [role="dialog"], [data-keep-selection]',
        )
      )
        return
      clear()
    }
    document.addEventListener('click', onClick)
    return () => document.removeEventListener('click', onClick)
  }, [enabled, clear])
}

// scopeOf 是这个分类看的是平时的照片、隐藏了的还是删除了的，决定选中后有哪些操作
function scopeOf(filter: Filter) {
  return filter.view === 'hidden' ? 'hidden' : filter.view === 'deleted' ? 'deleted' : 'normal'
}

// useDismissInfo：信息卡出现后，滚动（位置会对不上）、点页面上任何地方、按 Esc 都收起
function useDismissInfo(shown: boolean, hide: () => void) {
  useEffect(() => {
    if (!shown) return
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && hide()
    window.addEventListener('scroll', hide, { passive: true })
    window.addEventListener('pointerdown', hide)
    window.addEventListener('keydown', onKey)
    return () => {
      window.removeEventListener('scroll', hide)
      window.removeEventListener('pointerdown', hide)
      window.removeEventListener('keydown', onKey)
    }
  }, [shown, hide])
}

// pageTitle 是大标题：选了日期就是那段时间，图库是「全部照片」（内嵌进 YesNAS 时和左边菜单一样叫「图库」），其他分类、相册就是名字。
// 不跟着滚动换成屏幕上照片的日期（看着乱，标题宽度变来变去还像在抖）；现在看到哪天在右边的时间线上
function pageTitle(view: View, range: DateRange | null): string {
  if (range) return range.label
  return view.path === LIBRARY.path && !EMBEDDED ? t('全部照片') : view.title
}

const HEAD_HEIGHT = 140 // 相册、人物顶上那一块（AlbumHead、PersonHead）到分割线下面的高度
const COLLAGE_PHOTOS = 12 // 内嵌进 YesNAS 时，相册里不超过这么多张就拼图，再多用整齐的网格

// pageSubtitle：「34 张照片、1 个视频 · 2.3 GB」，前面加上分类的说明（例如「最近 30 天」）。
function pageSubtitle(view: View, summary: AssetSummary): string {
  const counts = formatCounts(summary)
  return [view.note, counts].filter(Boolean).join(' · ')
}

// nextPaint 等 React 把新加载的照片画出来，页面变高之后才能滚过去
const nextPaint = () => new Promise<void>((resolve) => setTimeout(resolve, 32))

const FAVORITES_SORT: SortChoice = { by: 'favorited', dir: 'desc' } // 「收藏」默认：最近收藏的在前

// parseSort 读记在浏览器里的排序（「taken-desc」「favorited-asc」），没记过的用 fallback
function parseSort(key: string, fallback: SortChoice): SortChoice {
  const [by, dir] = key.split('-')
  if (by !== 'taken' && by !== 'added' && by !== 'favorited') return fallback
  return { by, dir: dir === 'asc' ? 'asc' : 'desc' }
}
