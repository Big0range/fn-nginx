import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { fileURLToPath, URL } from 'node:url'

// 生产构建产物写入 app/server/public，由现有 Express 静态托管直接对外提供。
// 统一网关会把 /app/simple-nginx 前缀原样转发， Express 再剥掉该前缀，
// 因此构建后的静态资源统一使用该前缀，dev 模式下仍使用根路径并代理到后端。
export default defineConfig(({ command }) => ({
  base: command === 'serve' ? '/' : '/app/simple-nginx/',
  plugins: [vue()],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  build: {
    outDir: '../app/server/public',
    // 该目录是 Express 的静态根，里面还有其他被跟踪的文件（如 stylesheets/），
    // 不能整体清空，否则会误删。构建只覆盖 index.html 并写入 assets/。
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
}))
