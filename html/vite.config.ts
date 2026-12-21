import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { fileURLToPath, URL } from 'node:url'

// 生产构建产物写入 server/public，由 Express 静态托管直接对外提供。
// 普通 Linux 下页面挂在根路径 /，接口同为 /api，不再依赖网关前缀。
export default defineConfig({
  base: '/',
  plugins: [vue()],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  build: {
    outDir: '../server/public',
    // 该目录是 Express 的静态根，构建只覆盖 index.html 并写入 assets/。
    emptyOutDir: false,
    assetsDir: 'assets',
    chunkSizeWarningLimit: 1200,
    rollupOptions: {
      output: {
        manualChunks: {
          vue: ['vue'],
          'naive-ui': ['naive-ui'],
        },
      },
    },
  },
  server: {
    port: 5173,
    proxy: {
      '/api': {
        target: 'http://127.0.0.1:12400',
        changeOrigin: false,
      },
    },
  },
  preview: {
    port: 4173,
  },
})
