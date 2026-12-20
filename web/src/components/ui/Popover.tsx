import type { LucideIcon } from 'lucide-react'
import { type ReactNode, useRef } from 'react'
import { useDismiss } from '@/hooks/useDismiss'
import { EMBEDDED } from '@/lib/base'
import { cx } from '@/lib/cx'
import Tooltip from './Tooltip'

// Popover 是按钮下面弹出的面板（菜单、星级、相册列表……），点外面或按 Esc 关闭。
// align 是面板和按钮怎么对齐：center 居中，start 左边对齐（按钮靠近窗口左边时用），end 右边对齐（靠近右边时用），免得面板伸出窗口；
// group 是和整组按钮的右边对齐（外面那组要有 relative），点哪个按钮面板都在同一处展开。
export type PopoverAlign = 'center' | 'start' | 'end' | 'group'

export default function Popover({
  trigger,
  open,
  onClose,
  align = 'center',
  className,
  children,
}: {
  trigger: ReactNode
  open: boolean
  onClose: () => void
  align?: PopoverAlign
  className?: string
  children: ReactNode
}) {
  const anchor = useRef<HTMLDivElement>(null)
  useDismiss(anchor, open, onClose)
  return (
    <div ref={anchor} className={align === 'group' ? undefined : 'relative'}>
      {trigger}
      {open && (
        <div
          role="menu"
          className={cx(
            'popover-card glass-menu absolute top-full z-40 mt-2 rounded-panel',
            align === 'center' ? 'left-1/2 -translate-x-1/2' : align === 'start' ? 'left-0' : 'right-0',
            className ?? menuPad,
          )}
        >
          {children}
        </div>
      )}
    </div>
  )
}

// menuPad 是菜单四周的留白；menuTitle 是菜单里一组上面的小标题。内嵌进 YesNAS 时宽松一些，和它的菜单一样
export const menuPad = EMBEDDED ? 'p-3' : 'p-1'
export const menuTitle = EMBEDDED
  ? 'px-3 py-1 text-caption text-muted'
  : 'px-3 pt-1.5 pb-1 text-caption font-medium text-muted'

// menuItemClass 是菜单里一行的样子：左边图标、右边文字，鼠标移上去一块圆角的浅色高亮。
// 所有菜单（按钮弹出的菜单、下拉选择、输入框的下拉提示）都用它，大小、间距一致
export const menuItemClass = EMBEDDED
  ? 'flex w-full min-h-9 items-center gap-3 rounded-item px-3 py-1.5 text-left text-body whitespace-nowrap transition-colors hover:bg-fg/[0.05] hover:text-fg focus-visible:bg-fg/[0.05] focus-visible:outline-none disabled:pointer-events-none disabled:opacity-40'
  : 'flex w-full min-h-8 items-center gap-2.5 rounded-item px-2.5 py-1.5 text-left text-body whitespace-nowrap transition-colors hover:bg-fg/[0.07] focus-visible:bg-fg/[0.07] focus-visible:outline-none disabled:pointer-events-none disabled:opacity-40'

// choiceClass 是内嵌时可以选的一行的颜色：选中的整行亮一点（不打勾），没选的字灰一点；active 是键盘移到的那行
export const choiceClass = (on: boolean, active = false) =>
  on ? 'bg-fg/[0.08]! font-medium text-fg' : cx('text-fg/75', active && 'bg-fg/[0.05] text-fg')

// MenuItem 是菜单里的一行：图标 + 文字，可以在右边放点别的（例如数量）
export function MenuItem({
  icon: Icon,
  label,
  hint,
  danger,
  disabled,
  onClick,
}: {
  icon?: LucideIcon
  label: ReactNode
  hint?: ReactNode
  danger?: boolean
  disabled?: boolean
  onClick: () => void
}) {
  return (
    <button
      type="button"
      role="menuitem"
      disabled={disabled}
      onClick={onClick}
      className={cx(menuItemClass, danger ? 'text-danger hover:text-danger!' : EMBEDDED ? 'text-fg/75' : 'text-fg')}
    >
      {Icon && <Icon className={cx('size-4 shrink-0', !danger && !EMBEDDED && 'text-fg/75')} strokeWidth={1.7} />}
      <span className="min-w-0 flex-1 truncate">{label}</span>
      {hint && <span className="shrink-0 text-caption text-muted tabular-nums">{hint}</span>}
    </button>
  )
}

export function MenuDivider() {
  return <div className={cx('h-px bg-line', EMBEDDED ? 'mx-3 my-2' : 'mx-1 my-1.5')} />
}

// ToolbarButton 是工具栏上只有图标的按钮，鼠标停上去显示名字
export function ToolbarButton({
  icon: Icon,
  label,
  filled,
  disabled,
  pressed,
  onClick,
}: {
  icon: LucideIcon
  label: string
  filled?: boolean // 图标填实，例如已经收藏
  disabled?: boolean
  pressed?: boolean // 它的菜单正打开着
  onClick: () => void
}) {
  return (
    <Tooltip label={pressed ? null : label}>
      <button
        type="button"
        aria-label={label}
        disabled={disabled}
        onClick={onClick}
        className={cx(
          // 工具栏的按钮不用彩色，和 Windows「照片」一样是中性的图标，鼠标移上去浅浅一层底色
          'flex size-7 items-center justify-center rounded-full text-muted transition hover:bg-fg/[0.06] hover:text-fg active:scale-90 disabled:opacity-40',
          pressed && 'bg-fg/[0.07] text-fg',
        )}
      >
        <Icon className={cx('size-4', filled && 'fill-current')} strokeWidth={1.8} />
      </button>
    </Tooltip>
  )
}
