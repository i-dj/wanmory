import { Check, ChevronDown, ChevronsUpDown } from 'lucide-react'
import { type ReactNode, useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useAnchorPosition } from '@/hooks/useAnchorPosition'
import { cx } from '@/lib/cx'
import { EMBEDDED } from '@/lib/base'
import { choiceClass, MenuDivider, menuItemClass, menuPad, menuTitle } from './Popover'

type Option = [value: string, label: ReactNode]

// Select 是下拉选择。不用原生 <select>：系统画的菜单改不了样式，和页面上别的菜单对不上。
// 菜单放到 body 下、浮在按钮下面（对话框里也不会被裁掉、不会撑出滚动条），选中的那项前面打勾；
// 键盘：上下方向键移动，回车或空格选，Esc 收起（只收起菜单，不关掉外面的对话框）。
// 内嵌进 YesNAS 时不打勾，选中的整行亮一点。options 里放 null 是一条分隔线，放一段文字是下面那组的小标题。bare 是没有底色、占满父元素高度的样子，用在几段连在一起的输入框里
export default function Select({
  value,
  onChange,
  options,
  label,
  className,
  disabled,
  bare,
}: {
  value: string
  onChange: (value: string) => void
  options: (Option | string | null)[]
  label: string // 给读屏用
  className?: string
  disabled?: boolean
  bare?: boolean
}) {
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(-1) // 键盘移到的那一项（options 里的下标）
  const activeRef = useRef(active)
  activeRef.current = active
  const button = useRef<HTMLButtonElement>(null)
  const menu = useRef<HTMLDivElement>(null)
  const position = useAnchorPosition(button, open, { minWidth: 140 })
  const placed = open && !!position // 位置算好了，菜单才画出来
  const isOption = (o: Option | string | null): o is Option => Array.isArray(o)
  const current = options.filter(isOption).find((o) => o[0] === value)
  const Chevron = bare ? ChevronDown : ChevronsUpDown

  const choose = (v: string) => {
    onChange(v)
    setOpen(false)
    button.current?.focus()
  }
  const openMenu = () => {
    setActive(options.findIndex((o) => isOption(o) && o[0] === value))
    setOpen(true)
  }

  // 打开时：点外面收起；键盘在菜单里移动（焦点一直留在按钮上）。每次渲染重新挂，拿到最新的 options 和 onChange
  useEffect(() => {
    if (!open) return
    const move = (step: number) =>
      setActive((i) => {
        for (let n = 1; n <= options.length; n++) {
          const j = (i + step * n + options.length * n) % options.length
          if (isOption(options[j])) return j
        }
        return i
      })
    const onDown = (e: MouseEvent) => {
      const t = e.target as Node
      if (!button.current?.contains(t) && !menu.current?.contains(t)) setOpen(false)
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopImmediatePropagation()
        setOpen(false)
      } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault()
        move(e.key === 'ArrowDown' ? 1 : -1)
      } else if (e.key === 'Enter' || e.key === ' ') {
        e.preventDefault()
        e.stopImmediatePropagation()
        const o = options[activeRef.current]
        if (isOption(o)) choose(o[0])
      } else if (e.key === 'Tab') setOpen(false)
    }
    document.addEventListener('mousedown', onDown)
    document.addEventListener('keydown', onKey, true)
    return () => {
      document.removeEventListener('mousedown', onDown)
      document.removeEventListener('keydown', onKey, true)
    }
  })

  // 打开时把选中的那项滚到看得见的地方
  useEffect(() => {
    if (placed && active >= 0)
      menu.current?.querySelector(`[data-index="${active}"]`)?.scrollIntoView({ block: 'nearest' })
  }, [placed, active])

  return (
    <span className={cx('relative inline-flex', className)}>
      <button
        ref={button}
        type="button"
        aria-label={label}
        aria-haspopup="listbox"
        aria-expanded={open}
        disabled={disabled}
        onClick={() => (open ? setOpen(false) : openMenu())}
        onKeyDown={(e) => {
          if (!open && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) {
            e.preventDefault()
            openMenu()
          }
        }}
        className={cx(
          'flex w-full min-w-0 items-center pr-8 pl-3 text-left text-body text-fg outline-none disabled:cursor-default disabled:opacity-50',
          bare
            ? 'h-full hover:bg-line/40 focus-visible:bg-line/40'
            : 'rounded-control bg-line/60 py-1.5 hover:bg-line focus-visible:ring-2 focus-visible:ring-accent/40',
          open && (bare ? 'bg-line/40' : 'bg-line'),
        )}
      >
        <span className="truncate">{current?.[1] ?? ''}</span>
      </button>
      <Chevron
        className={cx(
          'pointer-events-none absolute top-1/2 right-2.5 size-3.5 -translate-y-1/2 text-muted transition-transform',
          bare && open && 'rotate-180',
        )}
        strokeWidth={2}
      />
      {open &&
        position &&
        createPortal(
          // 深色的画面（幻灯片）里，菜单虽然放在 body 下，也用深色
          <div className={cx('contents', button.current?.closest('.theme-dark') && 'theme-dark')}>
            <div
              ref={menu}
              role="listbox"
              aria-label={label}
              style={position}
              className={cx(
                'popover-card glass-menu fixed z-70 overflow-y-auto rounded-panel',
                menuPad,
                EMBEDDED && 'space-y-1',
              )}
            >
              {options.map((o, i) =>
                isOption(o) ? (
                  <button
                    key={o[0]}
                    type="button"
                    role="option"
                    tabIndex={-1}
                    data-index={i}
                    aria-selected={o[0] === value}
                    onMouseEnter={() => setActive(i)}
                    onClick={() => choose(o[0])}
                    className={cx(
                      menuItemClass,
                      EMBEDDED
                        ? choiceClass(o[0] === value, i === active)
                        : cx('gap-2 pr-4 pl-2', i === active && 'bg-fg/[0.07]'),
                    )}
                  >
                    {!EMBEDDED && (
                      <span className="flex size-4 shrink-0 items-center justify-center">
                        {o[0] === value && <Check className="size-4 text-accent" strokeWidth={2.6} />}
                      </span>
                    )}
                    <span className={cx('truncate', o[0] === value && 'font-medium')}>{o[1]}</span>
                  </button>
                ) : o ? (
                  <div key={`group-${i}`} className={cx(menuTitle, i > 0 && 'mt-3')}>
                    {o}
                  </div>
                ) : (
                  <MenuDivider key={`sep-${i}`} />
                ),
              )}
            </div>
          </div>,
          document.body,
        )}
    </span>
  )
}
