import { fileURLToPath } from 'node:url'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// 开发时 /api 转发给本机的 Go 后端（make run）；WANMORY_API 可以换成别的后端，例如压力测试用的。
// 模式 yesnas 是内嵌进 YesNAS 的版本（见 src/lib/base.ts）：打包到 dist/yesnas/，地址都写成相对的（./），
// 由后端在 index.html 里写上实际挂的路径；public/ 里的音乐不再复制一份，后端从 dist/ 里给
export default defineConfig(({ mode }) => ({
  plugins: [react(), tailwindcss()],
  publicDir: mode === 'yesnas' ? false : 'public',
  // import '@/lib/api' 指向 src/lib/api，不用写一串 ../../
  resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
  server: {
    proxy: {
      '/api': {
        target: process.env.WANMORY_API ?? 'http://127.0.0.1:8080',
        // 保留浏览器原来的 Host（localhost:5173）。分片上传时后端按 Host 生成上传地址，
        // 改成 8080 的话浏览器会把数据直接发到 8080，跨域被拦，上传卡住不动
        changeOrigin: false,
      },
    },
  },
}))
