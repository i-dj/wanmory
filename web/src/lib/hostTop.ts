// 内嵌在 YesNAS 里时，页面伸到它半透明的顶栏下面，顶上这一段（--host-top，见 lib/base.ts）看不见：
// 浮在按钮上面的提示、往上弹的菜单不能放进去，会被顶栏盖住
export function hostTop() {
  return Number.parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--host-top')) || 0
}
