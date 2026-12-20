import {
  ArrowRight,
  CalendarX,
  Clock,
  EyeOff,
  Heart,
  CirclePlus,
  type LucideIcon,
  Play,
  RotateCcw,
  SearchX,
  Sparkles,
  Star,
} from 'lucide-react'
import type { ReactNode } from 'react'
import EmptyState, { EMPTY_BUTTON } from '@/components/ui/EmptyState'
import { withBase } from '@/lib/base'
import { DELETED, FAVORITES, HIDDEN, LIBRARY, RATED, RECENT, VIDEOS, type View } from '@/lib/views'
import { t } from '@/i18n'

// 每一页空着时写什么。library：下面放「前往图库」（东西要到图库里去点）
interface Blank {
  icon: LucideIcon
  tone?: string
  solid?: boolean
  title: string
  hint?: string
  library?: boolean
}

const BLANKS: Record<string, Blank> = {
  [FAVORITES.path]: {
    icon: Heart,
    tone: 'text-[#ff6b81]',
    solid: true,
    title: t('还没有收藏'),
    hint: t('点按爱心，收藏喜欢的照片和视频。'),
    library: true,
  },
  [RATED.path]: {
    icon: Star,
    solid: true,
    title: t('还没有评星的照片'),
    hint: t('在图库中为照片评星，就能在这里按星级查看。'),
    library: true,
  },
  [VIDEOS.path]: { icon: Play, solid: true, title: t('还没有视频'), hint: t('上传的视频会显示在这里。') },
  [RECENT.path]: {
    icon: Clock,
    title: t('最近没有添加照片'),
    hint: t('最近 30 天添加的照片和视频会显示在这里。'),
  },
  [HIDDEN.path]: { icon: EyeOff, title: t('没有隐藏的照片或视频'), hint: t('隐藏的照片和视频会显示在这里。') },
  [DELETED.path]: {
    icon: RotateCcw,
    title: t('最近删除为空'),
    hint: t('删除的照片和视频会暂时保留在这里，方便恢复。'),
  },
}

function blankOf(view: View): Blank {
  if (BLANKS[view.path]) return BLANKS[view.path]
  if (view.path.startsWith('/category/'))
    return {
      icon: Sparkles,
      tone: AI_TONE,
      title: t('还没有{label}照片', { label: view.title }),
      hint: t('AI 认出后会自动显示在这里。'),
    }
  if (view.path.startsWith('/search/'))
    return view.filter.q
      ? { icon: SearchX, title: t('没有搜到照片'), hint: t('换个说法试试，比如「海边」「生日蛋糕」。') }
      : { icon: SearchX, title: t('没有符合筛选条件的照片') }
  return { icon: CirclePlus, title: t('还没有照片') }
}

const AI_TONE = 'text-[#8b7bff]'

// EmptyPhotos 是内嵌进 YesNAS 时照片页空着的样子（独立的在 PhotosPage 里）：选了日期、筛没了、
// 智能相册没有符合条件的、还是这一页本来就空，各写各的
export default function EmptyPhotos({
  view,
  range,
  filtered,
  smart,
  guest,
  hint,
  navigate,
  onShowAll,
  onClearFilter,
  onEditRules,
}: {
  view: View
  range?: string // 选了的日期
  filtered: boolean
  smart: boolean // 按条件自动收照片的智能相册
  guest?: boolean // 访客：不能评星、收藏，不教
  hint?: ReactNode // 可以拖进来上传时的说明
  navigate: (to: string) => void
  onShowAll: () => void
  onClearFilter: () => void
  onEditRules?: () => void // 不给就是不能改
}) {
  if (range)
    return (
      <EmptyState
        icon={CalendarX}
        title={t('{label}没有照片', { label: range })}
        action={<TextButton onClick={onShowAll}>{t('显示全部')}</TextButton>}
      />
    )
  if (filtered)
    return (
      <EmptyState
        icon={SearchX}
        title={t('没有符合筛选条件的照片')}
        action={<TextButton onClick={onClearFilter}>{t('清除筛选')}</TextButton>}
      />
    )
  if (smart)
    return (
      <EmptyState
        icon={Sparkles}
        tone={AI_TONE}
        solid
        title={t('暂无符合条件的照片')}
        hint={t('符合条件的照片会自动加入这个相册。')}
        action={onEditRules && <TextButton onClick={onEditRules}>{t('编辑条件')}</TextButton>}
      />
    )
  const blank = blankOf(view)
  const teach = !(guest && blank.library)
  return (
    <EmptyState
      icon={blank.icon}
      tone={blank.tone}
      solid={blank.solid}
      title={blank.title}
      hint={hint || (teach && blank.hint)}
      action={
        blank.library &&
        teach && (
          <a
            href={withBase(LIBRARY.path)}
            onClick={(e) => {
              e.preventDefault()
              navigate(LIBRARY.path)
            }}
            className={EMPTY_BUTTON}
          >
            {t('前往图库')}
            <ArrowRight className="size-4" strokeWidth={1.8} />
          </a>
        )
      }
    />
  )
}

function TextButton({ onClick, children }: { onClick: () => void; children: ReactNode }) {
  return (
    <button type="button" onClick={onClick} className={EMPTY_BUTTON}>
      {children}
    </button>
  )
}
