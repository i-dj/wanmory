import { Star } from 'lucide-react'
import { cx } from '@/lib/cx'
import { STARS } from '@/lib/views'
import { t } from '@/i18n'

// StarFilter 是「星级」页顶上的一排：1 星到 5 星，可以多选，再点一下取消；都没选就是全部
export default function StarFilter({
  value,
  onChange,
  className,
}: {
  value: number[]
  onChange: (value: number[]) => void
  className?: string
}) {
  const toggle = (n: number) => {
    const next = STARS.filter((s) => (s === n ? !value.includes(n) : value.includes(s)))
    onChange(next.length === STARS.length ? [] : next)
  }
  return (
    <div role="group" aria-label={t('星级')} className={cx('items-center gap-1.5', className)}>
      {STARS.map((n) => {
        const on = value.includes(n)
        return (
          <button
            key={n}
            type="button"
            aria-pressed={on}
            aria-label={t('{n} 星', { n })}
            onClick={() => toggle(n)}
            className={cx(
              'flex h-7 items-center gap-1 rounded-full px-2.5 text-chip tabular-nums transition-colors',
              on ? 'bg-fg/[0.14] text-fg' : 'bg-fg/[0.05] text-muted hover:bg-fg/[0.09] hover:text-fg',
            )}
          >
            {n}
            <Star className={cx('size-3.5', on && 'fill-current text-accent')} strokeWidth={1.8} />
          </button>
        )
      })}
    </div>
  )
}
