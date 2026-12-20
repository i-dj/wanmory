import { t } from '@/i18n'
import type { Asset } from './api'

// 删除确认里的话：DeleteConfirm 那张卡片，和内嵌进 YesNAS 时它的确认框，说的一样。
// total 是一共几张：全部删除时还有没加载的，按这个数说；permanent 是「最近删除」里的永久删除
export function deleteText(assets: Asset[], total?: number, permanent?: boolean) {
  const photos = assets.filter((a) => a.type !== 'video').length
  const videos = assets.length - photos
  // 只有照片或只有视频时写清是哪种，混在一起就只说几项，标题短一点
  const what =
    total !== undefined
      ? t('全部 {v0} 项', { v0: total.toLocaleString() })
      : videos === 0
        ? t('{photos} 张照片', { photos })
        : photos === 0
          ? t('{videos} 个视频', { videos })
          : t('{length} 项', { length: assets.length })
  return {
    title: permanent ? t('永久删除 {what}？', { what }) : t('删除 {what}？', { what }),
    message: permanent ? t('原始文件也会从磁盘上删除，无法恢复') : t('可在最近删除中恢复'),
    confirm: permanent ? t('永久删除') : t('删除'),
    // 选了别人传的照片，不归他删
    blocked: assets.length > 1 ? t('无法删除所选内容') : videos ? t('无法删除此视频') : t('无法删除此照片'),
  }
}
