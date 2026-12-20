import { ChevronLeft, Menu, Play } from 'lucide-react'
import { createContext, useContext, type ReactNode, type RefObject } from 'react'
import { cx } from '@/lib/cx'
import GlobalSearch from '@/components/photos/GlobalSearch'
import ActivityCapsule from './ActivityCapsule'
import Tooltip from '@/components/ui/Tooltip'
import { EMBEDDED, TOOLBAR_ICON } from '@/lib/base'
import { ALBUMS_PATH, PEOPLE_PATH } from '@/lib/views'
import { t } from '@/i18n'

// 内嵌进 YesNAS 时，点进相册、人物、地点这些二级页面，左边菜单收起来，顶栏左边换成「返回」，点了回到上一级、菜单回来（App 里给）
export const BackContext = createContext<{ to: string; go: (path: string) => void } | null>(null)

// 内嵌进 YesNAS、窄屏上：标题栏最右边的 ☰ 打开菜单（App 里给）
export const MenuContext = createContext<() => void>(() => {})

// PageHeader 是每一页顶上那一块（图库、相册、人物、足迹、连拍整理、设置都用它），各页高度、位置一样，切换页面时不跳：
//   固定栏（68px 高，滚动时停在顶上，半透明磨砂，底下一条细线）：左边搜索框（center，不给时是全局搜索，给 false 时没有），
//     右边按钮（right，例如日历、排序那一组和「幻灯片」），按钮左边是上传、后台任务的状态胶囊（ActivityCapsule）；
//   下面是标题块（跟着页面滚走）：粗体大标题，同一行后面跟着灰色的说明（subtitle，例如「22 个人」「7 个相册」），
//     再后面可以跟 titleAction（例如「显示全部」），右边是 aside（例如「已选 3 项」）。
//     beside 紧跟在标题后面、说明前面（例如足迹的「筛选」），和说明的字对齐。
// hero 代替标题块，例如人物页的头像和名字；hideTitle 时标题只留给读屏（写在页面别处，例如相册顶上的大图），有 aside 时那一行还在。
// ref 指向固定栏：照片网格据此算被挡住的高度。
// 内嵌进 YesNAS 时（见 lib/base）用 EmbeddedHeader：搜索用 YesNAS 的，没有大标题块
export default function PageHeader(props: HeaderProps) {
  return EMBEDDED ? <EmbeddedHeader {...props} /> : <StandaloneHeader {...props} />
}

type HeaderProps = {
  ref?: RefObject<HTMLDivElement | null>
  title: string
  subtitle?: ReactNode
  titleAction?: ReactNode
  beside?: ReactNode
  leading?: ReactNode
  center?: ReactNode
  right?: ReactNode
  aside?: ReactNode
  hero?: ReactNode
  hideTitle?: boolean
  plain?: boolean // 内嵌时用：固定栏只有返回，窄一点、底下没有分割线（相册、人物：头像和名字在下面，分割线在它们下面）
}

// BIG_TITLE 是内嵌进 YesNAS 时每一页左上角的大标题
const BIG_TITLE = 'text-[20px] leading-tight font-semibold tracking-tight md:text-[24px]'

// EmbeddedHeader 只有一条固定栏：左边大标题，后面跟着灰色的小字说明（「图库 2997 张照片」；hideTitle 时标题写在横幅上，只有说明），右边是选中提示（aside）和工具按钮。hero（人物页的头像和名字）照样在下面
function EmbeddedHeader({ ref, title, subtitle, titleAction, beside, leading, center, right, aside, hero, hideTitle, plain }: HeaderProps) {
  const back = useContext(BackContext)
  const openMenu = useContext(MenuContext)
  return (
    <>
      <header
        ref={ref}
        className={cx(
          'glass-bar sticky top-0 z-35 -mx-4 px-4 md:-mx-8 md:px-8',
          plain ? 'bg-page' : 'border-b border-divider', // 没有分割线的不透明，滚上去的字不透出来
        )}
      >
        <div className={cx('flex items-center gap-4', plain ? 'h-12 md:h-14' : 'h-14 md:h-17')}>
          {back && (
            <button
              type="button"
              onClick={() => back.go(back.to)}
              className="-ml-2 flex h-9 shrink-0 items-center gap-0.5 rounded-full pr-3 pl-1.5 text-body text-accent transition-colors hover:bg-fg/5 active:bg-fg/10 pointer-fine:h-8"
            >
              <ChevronLeft className="size-5" strokeWidth={2} />
              {back.to === ALBUMS_PATH ? t('相册') : back.to === PEOPLE_PATH ? t('人物') : t('返回')}
            </button>
          )}
          {leading}
          <div className={cx('flex min-w-0 flex-1 gap-3', center ? 'items-center' : 'items-baseline')}>
            {center ||
              (hero ? (
                <h1 className="sr-only">{title}</h1>
              ) : (
                <>
                  <h1
                    className={cx(
                      'shrink-0 truncate max-md:max-w-full md:max-w-[60%]',
                      BIG_TITLE,
                      hideTitle && 'sr-only',
                    )}
                  >
                    {title}
                  </h1>
                  {beside && <span className="flex shrink-0 self-center">{beside}</span>}
                  {/* 手机上右边有工具按钮时放不下说明，只留标题；标题写在横幅上时说明还在 */}
                  {subtitle && (
                    <span
                      className={cx(
                        'min-w-0 truncate text-chip text-muted tabular-nums',
                        !!right && !hideTitle && 'max-md:hidden',
                      )}
                    >
                      {subtitle}
                    </span>
                  )}
                  {titleAction && <span className="shrink-0 self-center">{titleAction}</span>}
                </>
              ))}
          </div>
          <div className="flex shrink-0 items-center gap-3">
            <ActivityCapsule />
            {aside}
            {right}
            {!back && (
              <button
                type="button"
                onClick={openMenu}
                aria-label={t('打开菜单')}
                className="-mr-2 flex size-9 items-center justify-center rounded-lg text-fg/80 transition-colors hover:bg-fg/[0.06] hover:text-fg md:hidden"
              >
                <Menu className="size-5" />
              </button>
            )}
          </div>
        </div>
      </header>
      {hero && <div className="page-title">{hero}</div>}
    </>
  )
}

function StandaloneHeader({
  ref,
  title,
  subtitle,
  titleAction,
  beside,
  leading,
  center,
  right,
  aside,
  hero,
  hideTitle,
}: HeaderProps) {
  return (
    <>
      <header
        ref={ref}
        className="glass-bar sticky top-13 z-35 -mx-4 border-b border-divider px-4 md:top-0 md:-mx-8 md:px-8"
      >
        <div className="flex h-17 items-center gap-4">
          {leading}
          {/* 中间没有东西时也占着，右边的按钮在各个页面上都待在同一个地方 */}
          <div className="flex min-w-0 flex-1 items-center">{center === undefined ? <GlobalSearch /> : center}</div>
          <div className="flex shrink-0 items-center gap-3">
            {/* 上传、后台任务的状态胶囊：有事在做时出现在工具按钮左边，每一页都有 */}
            <ActivityCapsule />
            {right}
          </div>
        </div>
      </header>
      {hero ? (
        <div className="page-title">
          <h1 className="sr-only">{title}</h1>
          {hero}
        </div>
      ) : (
        <div className={cx('page-title mt-7 flex items-end gap-4', hideTitle && !aside && 'sr-only')}>
          <div className={cx('min-w-0 flex-1', hideTitle && 'sr-only')}>
            {/* 标题太长（搜索的条件）时截断 */}
            <div className="flex h-11 min-w-0 items-baseline gap-3">
              <h1 className="max-w-[70%] shrink-0 truncate text-[28px] leading-tight font-bold tracking-tight md:text-[32px]">
                {title}
              </h1>
              {beside && <span className="-mx-1.5 flex shrink-0 self-center">{beside}</span>}
              {subtitle && <span className="min-w-0 truncate text-[17px] text-muted tabular-nums">{subtitle}</span>}
              {titleAction && <span className="shrink-0 self-center">{titleAction}</span>}
            </div>
          </div>
          {aside}
        </div>
      )}
    </>
  )
}

// HeaderTitle 是固定栏正中的页面名，代替搜索框（「系统设置」「我的账号」）；内嵌进 YesNAS 时和别的页面一样是左边的大标题
export function HeaderTitle({ children }: { children: string }) {
  return (
    <div className={cx('w-full', EMBEDDED ? cx('truncate', BIG_TITLE) : 'text-center text-heading font-semibold')}>
      {children}
    </div>
  )
}

// ToolGroup 是固定栏右边那一组图标按钮（日历、排序、筛选、显示大小……）排成一行（不画底色：每个按钮指上去自己有一层圆底，再套一层会像两圈），最后可以放播放按钮
export function ToolGroup({ children }: { children: ReactNode }) {
  return (
    <div className="flex h-9.5 items-center gap-0.5 rounded-full px-1">
      {children}
    </div>
  )
}

// PlayButton 是工具组最右边的橙色圆形播放按钮，只有图标，鼠标停上去显示 label（「幻灯片播放」「播放成长延时」）。
// 所有页面的播放都是它，位置、样子都一样。
// 给了 text 时是写着字的长条（内嵌进 YesNAS 时照片页最右边的「播放回忆」），深色底、细边框，
// 不和「添加照片」抢眼；窄屏上放不下字，还是圆的
export function PlayButton({
  label,
  text,
  onClick,
  disabled,
}: {
  label: string
  text?: string
  onClick: () => void
  disabled?: boolean
}) {
  return (
    <Tooltip label={text ? null : label}>
      <button
        type="button"
        onClick={onClick}
        disabled={disabled}
        aria-label={text ?? label}
        className={cx(
          'ml-0.5 flex size-7 shrink-0 items-center justify-center rounded-full transition disabled:opacity-45',
          text
            ? 'border border-line bg-fg/[0.04] text-fg hover:bg-fg/[0.08] md:ml-0 md:h-9 md:w-auto md:gap-1.5 md:rounded-md md:px-3 md:text-caption md:font-medium md:whitespace-nowrap md:pointer-fine:h-8'
            : cx('bg-accent text-on-accent hover:brightness-105 active:scale-90', TOOLBAR_ICON),
        )}
      >
        <Play className={cx('ml-0.5 size-3 fill-current', text && 'md:ml-0')} strokeWidth={2} />
        {text && <span className="max-md:hidden">{text}</span>}
      </button>
    </Tooltip>
  )
}
