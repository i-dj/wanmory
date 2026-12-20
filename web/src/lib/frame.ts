import type { CSSProperties } from 'react'
import type { Asset } from './api'

export type Size = { w: number; h: number }

// frame 算照片铺满画面时裁哪里，返回 object-position 和推近的中心。
// 有人脸的：人脸落在画面偏上一点、头顶留出空，所有人脸都在画面里；人脸太多太散、怎么裁都会切到人时返回 null，
// 这张不放进轮播。没有人脸的（风景）：裁得稍微偏上，天际线、塔尖这些多留一点
export function frame(a: Asset, box: Size): CSSProperties | null {
  const s = a.subject
  if (!s || !a.width || !a.height) return { objectPosition: '50% 40%' }
  const scale = Math.max(box.w / a.width, box.h / a.height)
  const vw = box.w / (a.width * scale) // 铺满时看得到图片宽度的几成
  const vh = box.h / (a.height * scale)
  const top = s.y - s.h * 0.4 // 人脸框从额头开始，往上留出头发
  const bottom = s.y + s.h
  if (bottom - top > vh * 0.95 || s.w > vw * 0.95) return null
  // 画面的上边：人脸中心放在画面 40% 高的地方，再保证头顶和下巴都在画面里
  let y = s.y + s.h / 2 - vh * 0.4
  y = Math.min(y, top - 0.02)
  y = Math.max(y, bottom + 0.02 - vh)
  y = Math.min(Math.max(y, 0), 1 - vh)
  let x = s.x + s.w / 2 - vw / 2
  x = Math.min(Math.max(x, 0), 1 - vw)
  const px = vw < 1 ? (x / (1 - vw)) * 100 : 50
  const py = vh < 1 ? (y / (1 - vh)) * 100 : 50
  // 推近的中心：人脸中心在画面里的位置
  const fx = ((s.x + s.w / 2 - x) / vw) * 100
  const fy = ((s.y + s.h / 2 - y) / vh) * 100
  return { objectPosition: `${px}% ${py}%`, transformOrigin: `${fx}% ${fy}%` }
}

// 照片改过（收藏、改日期……）后服务器返回的那份不带人脸的位置：记住列表里给过的，裁的位置不会跳
const faces = new Map<string, NonNullable<Asset['subject']>>()

// tilePosition 是网格里一张照片裁哪里：格子和照片一样比例时不裁
export function tilePosition(a: Asset, box: Size): CSSProperties {
  if (a.subject) faces.set(a.id, a.subject)
  return { objectPosition: frameFace({ ...a, subject: a.subject ?? faces.get(a.id) }, box).objectPosition }
}

// frameFace 和 frame 一样，裁不下所有人脸时也不放弃：对准人脸中间偏上（眼睛）的地方，不会只剩下巴和身子
export function frameFace(a: Asset, box: Size): CSSProperties {
  const whole = frame(a, box)
  const s = a.subject
  if (whole || !s || !a.width || !a.height) return whole ?? {}
  const scale = Math.max(box.w / a.width, box.h / a.height)
  const at = (center: number, seen: number) =>
    seen < 1 ? (Math.min(Math.max(center - seen / 2, 0), 1 - seen) / (1 - seen)) * 100 : 50
  const x = at(s.x + s.w / 2, box.w / (a.width * scale))
  const y = at(s.y + s.h * 0.4, box.h / (a.height * scale))
  return { objectPosition: `${x}% ${y}%` }
}
