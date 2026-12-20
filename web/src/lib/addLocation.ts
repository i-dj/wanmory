import { t } from '@/i18n'
import { showAlert } from './dialog'

// goAddLocation 是空的足迹上「添加地点」：到照片那里去，提示怎么加（地点要先选照片才能加）
export function goAddLocation(navigate: (to: string) => void, to: string) {
  navigate(to)
  showAlert(t('添加地点'), t('先选中照片，再点「{more} → {edit}」。', { more: t('更多'), edit: t('修改位置') }), 'info')
}
