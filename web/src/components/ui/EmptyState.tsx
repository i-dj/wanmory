import type { LucideIcon } from 'lucide-react'
import type { ReactNode } from 'react'

// EmptyState 是页面里「还没有东西」时的样子：一个圆角图标块、一句标题、需要时一两句说明；
// 没有背景光、没有按钮（添加照片的入口在页面右上角，不重复放）；说明只在有用的时候写。所有照片、相册、人物、足迹页面的空状态都用它
export default function EmptyState({
  icon: Icon,
  title,
  hint,
}: {
  icon: LucideIcon
  title: ReactNode
  hint?: ReactNode
}) {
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
