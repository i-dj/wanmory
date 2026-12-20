// 矢量底图（OpenFreeMap，数据是 OpenStreetMap 的）：地图在浏览器里画，什么屏幕、放多大都清晰，地名用界面的语言。
// 只在放进 YesNAS 的版本里用（见 mapSource.ts）。整个文件用到时才下载，画地图的 MapLibre 比较大。
// 样式用它的 positron（简单的浅灰），颜色自己定：浅色、深色各一套，其余（线多粗、到多大才显示）不变

import { maplibreGL } from '@maplibre/maplibre-gl-leaflet'
import L from 'leaflet'
import { setWorkerUrl, type StyleSpecification } from 'maplibre-gl'
import workerUrl from 'maplibre-gl/dist/maplibre-gl-worker.mjs?url'
import 'maplibre-gl/dist/maplibre-gl.css'
import './vectorMap.css'
import { locale } from '@/i18n'

setWorkerUrl(workerUrl)

const STYLE_URL = 'https://tiles.openfreemap.org/styles/positron'
const ATTRIBUTION =
  '© <a href="https://www.openstreetmap.org/copyright" target="_blank">OpenStreetMap</a> · <a href="https://openfreemap.org" target="_blank">OpenFreeMap</a> · <a href="https://www.openmaptiles.org/" target="_blank">OpenMapTiles</a>'

// 图层名 → [浅色, 深色]，用第一个对得上的
const COLORS: [RegExp, string, string][] = [
  [/^background$/, '#f3f1ed', '#17191d'],
  [/^waterway/, '#bcd3de', '#26343f'],
  [/^water$/, '#c6dbe5', '#202c36'],
  [/glacier|ice_shelf/, '#fbfcfc', '#23272d'],
  [/^park$|wood/, '#dfe8d6', '#1b241f'],
  [/residential/, '#ebe8e2', '#1c1f24'],
  [/^building$/, '#e5e1da', '#23272d'],
  [/pier/, '#f3f1ed', '#17191d'],
  [/aeroway/, '#e2dfd9', '#2a2f36'],
  [/railway.*dashline/, '#f3f1ed', '#17191d'],
  [/railway/, '#d6d1c9', '#31363e'],
  [/boundary/, '#b3aca2', '#59616d'],
  [/casing/, '#d8d2c8', '#15171a'],
  [/subtle/, '#dcd6cc', '#343a43'],
  [/inner/, '#ffffff', '#434a55'],
  [/path|minor/, '#e6e1d9', '#2a2f36'],
]
const TEXT: [RegExp, string, string][] = [
  [/^water/, '#5d8296', '#7d9db0'],
  [/city|country/, '#2b2724', '#eceef1'],
  [/town|village/, '#4a443f', '#c5cad1'],
  [/./, '#746c64', '#98a0ab'],
]

// 地名：界面的语言 → 英文 → 当地的写法。简体要 zh-Hans（很多地方的 name:zh 是繁体）
function placeName() {
  const l = locale()
  const mine = l === 'zh-CN' ? ['zh-Hans', 'zh'] : l === 'zh-TW' ? ['zh-Hant', 'zh'] : [l.split('-')[0]]
  return ['coalesce', ...[...mine, 'en'].map((k) => ['get', `name:${k}`]), ['get', 'name']]
}

let plain: Promise<StyleSpecification> | null = null

async function style(dark: boolean): Promise<StyleSpecification> {
  plain ??= fetch(STYLE_URL, { credentials: 'omit' }).then((r) => {
    if (!r.ok) throw new Error(`map style: ${r.status}`)
    return r.json() as Promise<StyleSpecification>
  })
  plain.catch(() => (plain = null)) // 下次再试
  const s = structuredClone(await plain)
  const pick = (list: typeof COLORS, id: string) => list.find(([re]) => re.test(id))?.[dark ? 2 : 1]
  for (const layer of s.layers) {
    const paint = (layer.paint ??= {}) as Record<string, unknown>
    const color = pick(COLORS, layer.id)
    if (layer.type === 'background' && color) paint['background-color'] = color
    if (layer.type === 'line' && color) paint['line-color'] = color
    if (layer.type === 'fill' && color) {
      paint['fill-color'] = color
      delete paint['fill-outline-color']
    }
    if (layer.type !== 'symbol') continue
    const layout = (layer.layout ??= {}) as Record<string, unknown>
    if (!JSON.stringify(layout['text-field'] ?? '').includes('name')) continue // 公路的编号，没有名字
    layout['text-field'] = placeName()
    paint['text-color'] = pick(TEXT, layer.id)
    paint['text-halo-color'] = dark ? '#17191d' : '#f8f6f3'
  }
  return s
}

// vectorLayer 是这张地图的矢量底图；画不了（浏览器不支持 WebGL）、拿不到样式时出错，由调用的地方换回图片
export async function vectorLayer(map: L.Map): Promise<L.Layer> {
  if (!document.createElement('canvas').getContext('webgl2')) throw new Error('no WebGL')
  const isDark = () => !!map.getContainer().closest('.theme-dark')
  let dark = isDark()
  const layer = maplibreGL({
    style: await style(dark),
    attributionControl: { customAttribution: ATTRIBUTION },
    // 中日韩的字用系统自己的字体画，不用一块一块下载
    localIdeographFontFamily: '"PingFang SC", "Microsoft YaHei", "Noto Sans CJK SC", sans-serif',
    fadeDuration: 0,
  } as Parameters<typeof maplibreGL>[0]) as unknown as L.Layer & {
    getMaplibreMap(): { setStyle(s: StyleSpecification): void } | null
  }
  // 换了浅色、深色主题，地图跟着换
  const watch = new MutationObserver(() => {
    if (isDark() === dark) return
    dark = !dark
    void style(dark).then((s) => layer.getMaplibreMap()?.setStyle(s))
  })
  layer.on('add', () => watch.observe(document.documentElement, { attributeFilter: ['class'] }))
  layer.on('remove', () => watch.disconnect())
  return layer
}
