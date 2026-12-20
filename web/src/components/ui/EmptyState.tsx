import type { LucideIcon } from 'lucide-react'
import type { ReactNode } from 'react'
import { EMBEDDED } from '@/lib/base'
import EmptyArt from './EmptyArt'

// EmptyState 是页面里「还没有东西」时的样子：一个圆角图标块、一句标题、需要时一两句说明；
// 没有背景光、没有按钮（添加照片的入口在页面右上角，不重复放）；说明只在有用的时候写。所有照片、相册、人物、足迹页面的空状态都用它。
// 内嵌进 YesNAS 时图标块换成一幅图（EmptyArt，icon 是角上的小图标，tone、solid 是它的颜色和填不填满），标题大一些，
// 下面可以有一个按钮（action，例如「前往图库」，用 EMPTY_BUTTON 的样子）
export default function EmptyState({
  icon: Icon,
  tone,
  solid,
  title,
  hint,
  action,
}: {
  icon: LucideIcon
  tone?: string
  solid?: boolean
  title: ReactNode
  hint?: ReactNode
  action?: ReactNode
}) {
  if (EMBEDDED) {
    return (
      <div className="mt-12 flex flex-col items-center px-4 py-12 text-center">
        <EmptyArt icon={Icon} tone={tone} solid={solid} />
        <p className="mt-7 text-[20px] leading-tight font-semibold text-balance">{title}</p>
        {hint && <div className="mt-3 max-w-md text-body text-balance text-muted">{hint}</div>}
        {action && <div className="mt-6">{action}</div>}
      </div>
    )
  }
  return (
    <div className="relative mt-16 flex flex-col items-center px-6 py-12 text-center">
      <span className="grid size-11 place-items-center rounded-xl border border-line bg-fg/[0.04] text-muted">
        <Icon className="size-5.5" strokeWidth={1.6} />
      </span>
      <p className="mt-4 text-body font-semibold">{title}</p>
      {hint && <p className="mt-1.5 max-w-md text-body text-muted">{hint}</p>}
    </div>
  )
}

// 填满的图钉中间留个圆孔
export const PIN_TONE = 'text-accent [&>circle]:fill-page [&>circle]:stroke-none'

export const EMPTY_BUTTON =
  'flex h-9 items-center gap-2 rounded-md bg-fg/[0.1] px-4 text-body font-medium transition-colors hover:bg-fg/[0.15]'
