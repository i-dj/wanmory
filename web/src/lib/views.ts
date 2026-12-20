// 网页左侧的分类：图库、最近添加、收藏、各星级、媒体类型、自动分类、已隐藏、最近删除。路径就是网址。

import type { Album, Asset, AssetStats, Filter, Person } from './api'
import { EMBEDDED } from './base'
import { t } from '@/i18n'

export interface View {
  path: string
  title: string
  filter: Filter
  empty: string // 没有照片时显示的话
  count?: (s: AssetStats) => number // 有多少张：侧边栏星级的提示里用（数量都写在页面标题下面，侧边栏不再重复）
  // timeline：按拍摄时间排成一整片，标题跟着滚动显示日期，右边有时间线，左上角能按日期查；
  // days：按 dayOf 的日子分组，每组一个小标题（「今天」「10月25日 星期六」），没有时间线和日历
  layout: 'timeline' | 'days'
  dayOf?: (a: Asset) => string // days 布局按哪个时间分组，和列表的排序一致
  note?: string // 标题下面的说明，放在照片数量前面
  byPlace?: boolean // 足迹里点开的地方：照片按城市分组（不按月），没有右边的时间线
}

export const LIBRARY: View = {
  path: '/',
  title: t('图库'),
  filter: {},
  empty: t('还没有照片。点左边的「上传文件」，或者把照片、视频拖进窗口。'),
  layout: 'timeline',
}

export const RECENT: View = {
  path: '/recent',
  title: t('最近添加'),
  filter: { view: 'recent' },
  empty: t('最近 30 天没有上传照片。'),
  layout: 'days',
  dayOf: (a) => a.created_at,
  note: t('最近 30 天'),
}

export const FAVORITES: View = {
  path: '/favorites',
  title: t('收藏'),
  filter: { favorite: true },
  empty: t('还没有收藏的照片。鼠标移到照片上，点左下角的 ♡ 就能收藏。'),
  layout: 'timeline',
}

export const RATINGS: View[] = [5, 4, 3, 2, 1].map((n) => ({
  path: `/rating/${n}`,
  title: t('{n} 星', { n }),
  filter: { rating: n },
  empty: t('还没有 {n} 星的照片。鼠标移到照片上，点右下角的星星就能评级。', { n }),
  count: (s: AssetStats) => s.ratings[n] ?? 0,
  layout: 'timeline',
}))

// 内嵌进 YesNAS 时「星级」是一页：评过星的都在里面，要看哪几个星级在页面顶上选（见 StarFilter）
export const STARS = [1, 2, 3, 4, 5]
export const RATED: View = {
  path: '/rated',
  title: t('星级'),
  filter: { ratings: STARS },
  empty: t('还没有照片'),
  layout: 'timeline',
}

export const HIDDEN: View = {
  path: '/hidden',
  title: t('已隐藏'),
  filter: { view: 'hidden' },
  empty: t('没有隐藏的照片。选中照片后在「更多」里点「隐藏」，它们就只会出现在这里。'),
  layout: 'days',
  dayOf: (a) => a.sort_time, // 按拍摄的日子
}

export const DELETED: View = {
  path: '/deleted',
  title: t('最近删除'),
  filter: { view: 'deleted' },
  empty: t('没有最近删除的项目。最近删除的照片和视频将显示在这里。'),
  layout: 'days',
  dayOf: (a) => a.deleted_at ?? a.sort_time, // 按删除的日子
}

// 自动分类：AI 看照片内容分出来的（截图还认文件名和 iPhone 的标记）。键和后端 clip 包里的一致。
// more 的几类（截图、文档、证件）在菜单「分类」里收在「更多」下面
export const CATEGORIES: { key: string; label: string; more?: boolean }[] = [
  { key: 'scenery', label: t('风景'), more: true },
  { key: 'food', label: t('美食'), more: true },
  { key: 'pet', label: t('动物'), more: true }, // 键还叫 pet（以前叫「宠物」），猫狗以外的鸟、动物园里的动物也算
  { key: 'plant', label: t('植物'), more: true },
  { key: 'screenshot', label: t('截图'), more: true }, // 手机、电脑、网页、聊天的截图
  { key: 'document', label: t('文档'), more: true },
  { key: 'id', label: t('证件'), more: true },
]
export const CATEGORY_VIEWS: View[] = CATEGORIES.map((c) => ({
  path: `/category/${c.key}`,
  title: c.label,
  filter: { tag: c.key },
  empty: t('还没有认出{label}。AI 服务看过照片内容以后，{label1}会自动出现在这里。', {
    label: c.label,
    label1: c.label,
  }),
  layout: 'timeline',
}))

// 视频：按文件类型分，不用等 AI。菜单「分类」里的一项
export const VIDEOS: View = {
  path: '/videos',
  title: t('视频'),
  filter: { kind: 'video' },
  empty: t('还没有视频。'),
  layout: 'timeline',
}

// 媒体类型：按文件本身分，不用等 AI。照片不含动图。工具栏的「筛选」菜单、搜索框的「类型」用
export const MEDIA_KINDS: { kind: NonNullable<Filter['kind']>; label: string }[] = [
  { kind: 'photo', label: t('照片') },
  { kind: 'video', label: t('视频') },
  { kind: 'gif', label: t('动图') },
]
export const kindLabel = (kind: Filter['kind']) => MEDIA_KINDS.find((k) => k.kind === kind)?.label ?? t('照片')
const PHOTO_VIEWS = [LIBRARY, RECENT, FAVORITES, VIDEOS, RATED, ...RATINGS, HIDDEN, DELETED, ...CATEGORY_VIEWS]

// SearchQuery 是搜索框里的搜索词和筛选条件，可以只有其中几样
export type SearchQuery = Pick<Filter, 'q' | 'camera' | 'lens' | 'tag' | 'kind' | 'person'>
const SEARCH_KEYS = ['q', 'person', 'tag', 'camera', 'lens', 'kind'] as const

export const searchPath = (query: SearchQuery) => {
  const params = new URLSearchParams()
  for (const k of SEARCH_KEYS) if (query[k]) params.set(k, query[k] as string)
  return `/search/${params.toString()}` // URLSearchParams 已经编码好了，「/」也编成了 %2F，整串是地址里的一段
}

// describeSearch 把搜索条件写成一行字：「“海边” · 小宝 · iPhone 16 Pro」
function describeSearch(query: SearchQuery, people: Person[]): string[] {
  const parts: string[] = []
  if (query.q) parts.push(`“${query.q}”`)
  if (query.person) {
    const p = people.find((x) => x.id === query.person)
    parts.push(p ? personName(p) : t('某个人'))
  }
  if (query.tag) parts.push(CATEGORIES.find((c) => c.key === query.tag)?.label ?? query.tag)
  if (query.camera) parts.push(query.camera)
  if (query.lens) parts.push(query.lens)
  if (query.kind) parts.push(kindLabel(query.kind))
  return parts
}

function searchRoute(path: string, people: Person[]): Route | undefined {
  const m = /^\/search\/([^/]*)$/.exec(path)
  if (!m) return undefined
  const params = new URLSearchParams(m[1])
  const query: SearchQuery = {}
  for (const k of SEARCH_KEYS) {
    const v = params.get(k)
    if (v) (query as Record<string, string>)[k] = v
  }
  if (query.kind && !MEDIA_KINDS.some((k) => k.kind === query.kind)) delete query.kind
  const [title = t('搜索'), ...rest] = describeSearch(query, people)
  return {
    view: {
      path,
      title,
      filter: query,
      empty: query.q
        ? t('没有搜到。换个说法试试，比如「海边」「生日蛋糕」「在游泳的宝宝」。')
        : t('没有符合这些条件的照片。'),
      layout: 'timeline',
      note: rest.join(' · '),
    },
    back: LIBRARY.path,
    sidebar: LIBRARY.path,
    search: query,
  }
}

// 那年今天的一个回忆：[from, to) 那几天拍的照片，按天分组
export const memoryPath = (from: string, to: string, label: string) =>
  `/memory/${encodeURIComponent(from)}/${encodeURIComponent(to)}/${encodeURIComponent(label)}`

function memoryRoute(path: string): Route | undefined {
  const m = /^\/memory\/([^/]+)\/([^/]+)\/([^/]+)$/.exec(path)
  if (!m) return undefined
  const [from, to, label] = m.slice(1).map(decodeURIComponent)
  return {
    view: {
      path,
      title: label,
      filter: { from, to, dated: true },
      empty: t('那几天的照片已经不在了。'),
      layout: 'days',
      dayOf: (a) => a.sort_time,
      note: t('那年今天'),
    },
    back: LIBRARY.path,
    sidebar: LIBRARY.path,
  }
}

export const PLACES_PATH = '/places' // 足迹：所有带地点的照片标在一张地图上
export const BURSTS_PATH = '/bursts' // 连拍整理
// 足迹地图上点开的一片：拍摄地点在 box（南、西、北、东）里的照片
// country 给了就只要拍在这个国家的（一个图钉跨了几个国家时按国家分开看）
export const areaPath = (box: [number, number, number, number], label: string, country?: string) =>
  `/places/${box.map((n) => n.toFixed(5)).join(',')}${country ? `/country/${country}` : ''}/${encodeURIComponent(label)}`

// 足迹网格里点开的一个城市：只要这个城市的照片（规则见 lib/places.ts 的 CityFilter），box 用来缩小范围
export const cityPath = (box: [number, number, number, number], spec: string, label: string) =>
  `/places/${box.map((n) => n.toFixed(5)).join(',')}/city/${encodeURIComponent(spec)}/${encodeURIComponent(label)}`

function areaRoute(path: string): Route | undefined {
  const m =
    /^\/places\/(-?[\d.]+),(-?[\d.]+),(-?[\d.]+),(-?[\d.]+)(?:\/city\/([^/]+))?(?:\/country\/([a-z]{2}))?\/([^/]+)$/.exec(
      path,
    )
  if (!m) return undefined
  const box = m.slice(1, 5).map(Number) as [number, number, number, number]
  const filter: Filter = { near: box }
  if (m[5]) filter.city = decodeURIComponent(m[5])
  if (m[6]) filter.country = m[6]
  return {
    view: {
      path,
      title: decodeURIComponent(m[7]),
      filter,
      byPlace: true,
      empty: t('这里的照片已经不在了。'),
      layout: 'timeline',
      note: t('足迹'),
    },
    back: PLACES_PATH,
    sidebar: PLACES_PATH,
  }
}

export const ALBUMS_PATH = '/albums' // 所有相册的封面
export const albumPath = (id: string) => `/album/${id}`
export const albumAddPath = (id: string) => `/album/${id}/add` // 从图库挑照片放进相册

// albumView 是一个相册的分类
function albumView(album: Album): View {
  return {
    path: albumPath(album.id),
    title: album.name,
    filter: { album: album.id },
    empty: t('相册里还没有照片。点右上角的「添加照片」，从图库里挑，或者从电脑上传。'),
    layout: 'timeline',
  }
}

export const PEOPLE_PATH = '/people' // 人物列表

// 人物页的几个标签：照片、成长（按年龄）、足迹（去过的地方）、合影（常一起出现的人）
export type PersonTab = 'photos' | 'growth' | 'places' | 'friends'
export const PERSON_TABS: { tab: PersonTab; label: string }[] = [
  { tab: 'photos', label: t('照片') },
  { tab: 'growth', label: t('成长') },
  { tab: 'places', label: t('足迹') },
  { tab: 'friends', label: t('合影') },
]
export const personPath = (id: string, tab: PersonTab = 'photos') =>
  tab === 'photos' ? `/person/${id}` : `/person/${id}/${tab}`
// 从「成长」「足迹」「合影」点进去看的一部分照片：某个年龄段、某个地方、和某人的合照
export const agePath = (id: string, from: string, to: string, label: string) =>
  `/person/${id}/age/${encodeURIComponent(from)}/${encodeURIComponent(to)}/${encodeURIComponent(label)}`
export const placePath = (id: string, box: [number, number, number, number], label: string) =>
  `/person/${id}/place/${box.map((n) => n.toFixed(4)).join(',')}/${encodeURIComponent(label)}`
export const withPath = (id: string, other: string) => `/person/${id}/with/${other}`

export const personName = (p: Person) => p.name || t('未命名的人')

// personView 是一个人的照片；part 给了时只是其中一部分（标题后面接上它的名字）
function personView(person: Person, part?: { path: string; title: string; filter: Filter }): View {
  return {
    path: part?.path ?? personPath(person.id),
    title: part?.title ?? personName(person),
    filter: { person: person.id, ...part?.filter },
    empty: part ? t('这里没有照片了。') : t('还没有找到这个人的照片。'),
    layout: 'timeline',
  }
}

// Route 是地址对应的页面：某个分类、某个人的照片，或者给某个相册挑照片。
// 人物的地址还有 tab（在哪个标签上）和 back（左上角返回到哪）
export type Route = {
  view: View
  album?: Album
  person?: Person
  tab?: PersonTab
  back?: string
  sidebar?: string // 侧边栏亮哪一项，不给就是 view.path
  search?: SearchQuery // 搜索结果：搜索框里显示这些条件
  picking?: Album
}

function findPersonRoute(path: string, people: Person[]): Route | undefined {
  const m = /^\/person\/([^/]+)(?:\/(.*))?$/.exec(path)
  const person = m && people.find((x) => x.id === m[1])
  if (!m || !person) return undefined
  const rest = (m[2] ?? '').split('/').map(decodeURIComponent)
  const name = personName(person)
  const part = (tab: PersonTab, title: string, filter: Filter): Route => ({
    view: personView(person, { path, title, filter }),
    person,
    back: personPath(person.id, tab),
  })
  switch (rest[0]) {
    case '':
      return { view: personView(person), person, tab: 'photos', back: PEOPLE_PATH }
    case 'growth':
    case 'places':
    case 'friends':
      return { view: personView(person), person, tab: rest[0], back: PEOPLE_PATH }
    case 'age':
      return rest.length === 4
        ? part('growth', `${name} · ${rest[3]}`, { from: rest[1], to: rest[2], dated: true })
        : undefined
    case 'place': {
      const box = rest[1]?.split(',').map(Number)
      if (rest.length !== 3 || box?.length !== 4 || box.some(Number.isNaN)) return undefined
      return part('places', `${name} · ${rest[2]}`, { near: box as [number, number, number, number] })
    }
    case 'with': {
      const other = people.find((x) => x.id === rest[1])
      if (!other) return undefined
      return part('friends', t('{name} 和 {v1}', { name, v1: personName(other) }), { with: other.id })
    }
  }
  return undefined
}

export function findRoute(path: string, albums: Album[], people: Person[]): Route | undefined {
  if (EMBEDDED && path.startsWith('/rating/')) return { view: RATED, sidebar: RATED.path } // 以前每个星级一页
  const fixed = PHOTO_VIEWS.find((v) => v.path === path)
  if (fixed) return { view: fixed } // 分类也在菜单「分类」里，亮它自己
  if (path.startsWith('/person/')) return findPersonRoute(path, people)
  if (path.startsWith('/memory/')) return memoryRoute(path)
  if (path.startsWith('/places/')) return areaRoute(path)
  if (path.startsWith('/search/')) return searchRoute(path, people)
  const m = /^\/album\/([^/]+)(\/add)?$/.exec(path)
  const album = m && albums.find((a) => a.id === m[1])
  if (!album) return undefined
  // 侧边栏亮「相册」；看相册时左上角能返回相册列表
  return m[2]
    ? { view: LIBRARY, picking: album, sidebar: ALBUMS_PATH }
    : { view: albumView(album), album, back: ALBUMS_PATH, sidebar: ALBUMS_PATH }
}
