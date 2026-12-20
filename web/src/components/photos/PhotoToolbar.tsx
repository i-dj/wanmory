import type { ReactNode, RefObject } from 'react'
import type { GridLayout } from '@/hooks/useGridLayout'
import PageHeader, { ToolGroup } from '@/components/layout/PageHeader'
import { EMBEDDED } from '@/lib/base'
import { MenuAlign, SizeMenu } from './ViewMenus'

// ViewTools 是日历、排序、筛选（menus）和显示大小那一组图标。一般在固定栏右边，内嵌时相册页放在第一个月份那一行的右边
export function ViewTools({ layout, menus, children }: { layout: GridLayout; menus: ReactNode; children?: ReactNode }) {
  return (
    <ToolGroup>
      {/* 在右边，下拉菜单和日历往左展开，不伸出窗口；内嵌时都和这一组的右边对齐 */}
      <MenuAlign value={EMBEDDED ? 'group' : 'end'}>
        <div className="relative flex items-center gap-0.5">
          {menus}
          <SizeMenu layout={layout} />
        </div>
      </MenuAlign>
      {children}
    </ToolGroup>
  )
}

// PhotoToolbar 是照片页顶上那一块（外框是各页共用的 PageHeader）：
// 固定栏左边是返回（leading）和搜索框，右边一个白色胶囊装着日历、排序、筛选（menus）、显示大小和「幻灯片」（tools），
// 胶囊外面是上传这类按钮（actions）；下面是粗体大标题（后面可以跟 titleAction，例如「显示全部」）和说明（照片数量），
// 右边（aside）例如「已选 3 项」。hero 代替标题块（人物页的头像和名字）。
// hideTitle 时标题和说明都不显示（写在页面上别的地方，例如相册顶上的大图），只留给读屏；有 aside 时那一行还在。
export default function PhotoToolbar({
  ref,
  layout,
  title,
  subtitle,
  titleAction,
  beside,
  leading,
  menus,
  search,
  tools,
  actions,
  aside,
  hero,
  hideTitle,
  plain,
  empty,
}: {
  ref?: RefObject<HTMLDivElement | null>
  layout: GridLayout
  title: string
  subtitle: string
  titleAction?: ReactNode // 标题后面的小东西，例如人物的标签、选了日期时的「显示全部」
  beside?: ReactNode // 紧跟在标题后面、照片数量前面，例如「星级」页的 1–5 星
  leading?: ReactNode // 最左边的按钮，例如返回
  menus?: ReactNode // 右边的日历、排序、筛选（显示大小工具栏自己放）；不给就一个图标都不放
  search?: ReactNode // 中间的搜索框
  tools?: ReactNode // 显示大小后面的按钮，例如播放、选中照片后的删除、下载
  actions?: ReactNode // 最右边，例如「上传」
  aside?: ReactNode // 说明那一行的右边
  hero?: ReactNode // 代替标题块
  hideTitle?: boolean
  plain?: boolean // 固定栏只有返回，没有分割线（见 PageHeader）
  empty?: boolean // 这一页什么都没有（空的「最近删除」）：右边的日历、排序、显示大小这些没用，都不放
}) {
  return (
    <PageHeader
      ref={ref}
      title={title}
      subtitle={subtitle}
      titleAction={titleAction}
      beside={beside}
      leading={leading}
      center={EMBEDDED ? undefined : search} // 内嵌进 YesNAS 时用它的搜索（⌘K），这里不放搜索框
      aside={aside}
      hero={hero}
      hideTitle={hideTitle}
      plain={plain}
      right={
        <>
          {!empty && menus && (
            <ViewTools layout={layout} menus={menus}>
              {!EMBEDDED && tools}
            </ViewTools>
          )}
          {/* 内嵌进 YesNAS 时播放是写着字的按钮，放在「添加照片」前面 */}
          {EMBEDDED && !empty && tools}
          {actions}
        </>
      }
    />
  )
}
