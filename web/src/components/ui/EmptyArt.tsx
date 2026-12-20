import type { LucideIcon } from 'lucide-react'
import { cx } from '@/lib/cx'

// EmptyArt 是内嵌进 YesNAS 时空页面上的图：两张叠着的照片，右上角一个彩色的小图标说明是哪一页（星、爱心、眼睛……）。
// tone 是图标的颜色（默认蓝色），solid 时填满
export default function EmptyArt({ icon: Icon, tone, solid }: { icon: LucideIcon; tone?: string; solid?: boolean }) {
  return (
    <svg viewBox="0 0 114 82" fill="none" aria-hidden="true" className="w-20">
      <g stroke="currentColor" strokeWidth={2.5} strokeLinecap="round" strokeLinejoin="round" className="text-fg/35">
        <path
          d="M17.5 73.5h-1a4.5 4.5 0 0 1-4.4-3.7L2.2 21.5a5 5 0 0 1 3.9-5.9L70.6 3a5 5 0 0 1 5.9 4l.6 3.5"
          opacity={0.75}
        />
        <path d="M80 22H29a5 5 0 0 0-5 5v48a5 5 0 0 0 5 5h67a5 5 0 0 0 5-5V34" />
        <circle cx={41} cy={39} r={7} />
        <path d="m32 69 18-14 8 5.5L74 49l19 14" />
      </g>
      <Icon
        x={85}
        y={2}
        width={27}
        height={27}
        strokeWidth={2.2}
        className={cx(tone ?? 'text-accent', solid && 'fill-current')}
      />
    </svg>
  )
}
