import PageHeader from '@/components/layout/PageHeader'
import { MapPin, MapPinned } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import WorldFootprint from '@/components/photos/WorldFootprint'
import { FilterMenu } from '@/components/photos/ViewMenus'
import CoverCard, { ALBUM_GRID } from '@/components/ui/CoverCard'
import Segmented from '@/components/ui/Segmented'
import { useLookups } from '@/hooks/useLookups'
import { usePersisted } from '@/hooks/usePersisted'
import { assetPoints, assetThumbUrl } from '@/lib/api'
import EmptyState, { EMPTY_BUTTON, PIN_TONE } from '@/components/ui/EmptyState'
import { goAddLocation } from '@/lib/addLocation'
import { EMBEDDED } from '@/lib/base'
import { useCurrentUser } from '@/lib/session'
import { cx } from '@/lib/cx'
import { formatCoords, formatMonthSpan } from '@/lib/format'
import { matchPoint, setFootprintFilter, useFootprintFilter } from '@/lib/footprintFilter'
import { cityInfo, peekCityInfo, type CityInfo, useMapsEnabled } from '@/lib/geo'
import { type City, cityFilter, citySpec, groupByCity, mergeCities } from '@/lib/places'
import type { Point } from '@/lib/pins'
import { cityPath, LIBRARY } from '@/lib/views'
import { t } from '@/i18n'

type Mode = 'map' | 'grid'
const MODES: { value: Mode; label: string }[] = [
  { value: 'map', label: t('地图') },
  { value: 'grid', label: t('网格') },
]
const MODE_KEY = 'wanmory.places.view' // 上次选的是地图还是网格

// PlacesPage 是「足迹」，右上角在地图、网格之间切换。
// 地图是一张平铺的世界地图，去过的国家暖色，照片钉在拍的地方、写上城市和国家；放大后换成街道地图，钉子越分越细（见 WorldFootprint）；
// 网格是每个城市一个相册（名字和去的月份，张数点进去再看），去过几个国家就按国家分组，只去过一个国家就按省（州）分组
export default function PlacesPage({ navigate }: { navigate: (to: string) => void }) {
  const { guest } = useCurrentUser()
  const mapsOn = useMapsEnabled()
  const [mode, setMode] = usePersisted<Mode>(MODE_KEY, (v) => MODES.find((m) => m.value === v)?.value ?? 'map')

  const [all, setAll] = useState<Point[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  // 标题后面的「筛选」：按成员。点进城市的照片列表也按它筛（见 lib/footprintFilter）
  const filter = useFootprintFilter()
  const points = useMemo(() => all && all.filter((p) => matchPoint(filter, p)), [all, filter])
  useEffect(() => {
    let alive = true
    assetPoints(true)
      .then((p) => alive && setAll(p))
      .catch((e) => alive && setError(e instanceof Error ? e.message : String(e)))
    return () => {
      alive = false
    }
  }, [])

  const cities = useMemo(() => (points ? groupByCity(points) : []), [points])
  // 每个城市叫什么、在哪个省和国家，一个个查（问过的存在浏览器里）
  const infos = useLookups(
    cities,
    (c) => c.key,
    (c) => cityInfo(c.lat, c.lon),
    mapsOn === true,
    (c) => peekCityInfo(c.lat, c.lon),
  )
  // 同名的合成一个（一个大城市两头离得远时会分成两个）；不同省的同名城市不合
  const merged = useMemo(() => {
    const keys: Record<string, string> = {}
    for (const [k, i] of Object.entries(infos)) keys[k] = `${i.city}\u0000${i.state ?? ''}`
    return mergeCities(cities, keys)
  }, [cities, infos])
  const groups = useMemo(() => groupCities(merged, infos), [merged, infos])
  const countryCount = useMemo(
    () => new Set(Object.values(infos).flatMap((i) => (i.country ? [i.country] : []))).size,
    [infos],
  )
  const nameOf = (c: City) => infos[c.key]?.city ?? (mapsOn === true ? '' : formatCoords(c.lat, c.lon))

  const count = points?.length ?? 0
  const onMap = mode === 'map'
  return (
    // 地图占满一屏（抵掉 main 底下的留白），网格照常往下排
    <section className={cx(onMap && '-mb-16 flex h-dvh flex-col pb-6')}>
      <PageHeader
        title={t('足迹')}
        // 标题后面紧跟着筛选：只按成员筛（谁传的）
        beside={
          <FilterMenu
            membersOnly
            value={filter.kinds}
            onChange={(kinds) => setFootprintFilter({ kinds })}
            uploaders={filter.uploaders}
            onUploaders={(uploaders) => setFootprintFilter({ uploaders })}
          />
        }
        subtitle={count ? summary(countryCount, merged.length, count) : ''}
        right={
          !(EMBEDDED && all?.length === 0) && (
            <Segmented toolbar label={t('显示方式')} segments={MODES} value={mode} onChange={setMode} />
          )
        }
      />
      {error && (
        <p className="mt-6 text-body text-danger">
          {t('没有读到：')}
          {error}
        </p>
      )}

      {points && points.length === 0 && (
        <EmptyState
          icon={EMBEDDED ? MapPin : MapPinned}
          tone={PIN_TONE}
          solid
          title={all?.length ? t('没有符合筛选的照片') : EMBEDDED ? t('还没有足迹') : t('还没有带地点的照片')}
          hint={
            all?.length
              ? undefined
              : EMBEDDED
                ? t('为照片添加拍摄地点，就能在地图上查看足迹。')
                : t('手机拍照时打开定位，照片里就会记下拍摄地点。')
          }
          action={
            !all?.length &&
            !guest && (
              <button type="button" onClick={() => goAddLocation(navigate, LIBRARY.path)} className={EMPTY_BUTTON}>
                {t('添加地点')}
              </button>
            )
          }
        />
      )}
      {/* 在线地图开没开还没读到时先不画：读到前后 online 变了，地图会整个重建，看着像闪两下 */}
      {onMap && count > 0 && mapsOn !== null && (
        <div className="mt-4 min-h-80 flex-1">
          <WorldFootprint points={points!} cities={merged} infos={infos} online={mapsOn === true} navigate={navigate} />
        </div>
      )}

      {mode === 'grid' &&
        groups.map((g) => (
          <section key={g.label} className="mt-8">
            {groups.length > 1 && <h2 className="text-heading font-semibold">{g.label}</h2>}
            <ul className={cx('mt-3', ALBUM_GRID)}>
              {g.cities.map((c) => (
                <li key={c.key}>
                  <CoverCard
                    src={assetThumbUrl(c.cover)}
                    title={nameOf(c)}
                    subtitle={formatMonthSpan(new Date(c.first * 1000), new Date(c.last * 1000))}
                    onClick={() =>
                      navigate(
                        cityPath(c.box, citySpec(cityFilter(c, merged)), nameOf(c) || formatCoords(c.lat, c.lon)),
                      )
                    }
                  />
                </li>
              ))}
            </ul>
          </section>
        ))}
    </section>
  )
}

// summary：「3 个国家 · 20 个城市 · 533 项」（照片和视频一起算），还没查到国家时先不写国家
function summary(countries: number, cities: number, items: number): string {
  const parts = [t('{v0} 个城市', { v0: cities.toLocaleString() }), t('{v0} 项', { v0: items.toLocaleString() })]
  if (countries > 0) parts.unshift(t('{v0} 个国家', { v0: countries.toLocaleString() }))
  return parts.join(' · ')
}

interface Group {
  label: string
  cities: City[]
  count: number // 照片和视频一共几个，照片多的组在前
}

// groupCities：去过几个国家就按国家分，只去过一个国家就按省（州）分；还没查到地名的放最后。
// 照片多的组在前，组里照片多的城市在前
function groupCities(cities: City[], infos: Record<string, CityInfo>): Group[] {
  const countries = new Set(cities.map((c) => infos[c.key]?.country).filter(Boolean))
  const byCountry = countries.size > 1
  const map = new Map<string, Group>()
  for (const c of cities) {
    const i = infos[c.key]
    const label = (byCountry ? i?.country : (i?.state ?? i?.country)) ?? t('其他地方')
    let g = map.get(label)
    if (!g) map.set(label, (g = { label, cities: [], count: 0 }))
    g.cities.push(c)
    g.count += c.count
  }
  return [...map.values()].sort((a, b) =>
    a.label === t('其他地方') ? 1 : b.label === t('其他地方') ? -1 : b.count - a.count,
  )
}
