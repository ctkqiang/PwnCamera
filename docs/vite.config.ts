import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// GitHub Pages 的项目站点路径是 /<仓库名>/，所以生产构建必须带 base。
// 本地开发与预览用 '/'，避免打开 dev server 还要在地址栏补仓库名。
//
// 也可以通过环境变量覆盖（例如自定义域名）：
//   DOCS_BASE=/ npm run build
const repositoryBase = process.env.DOCS_BASE ?? '/PwnCamera/'

export default defineConfig(({ command }) => ({
  plugins: [vue()],
  base: command === 'build' ? repositoryBase : '/',
  build: {
    outDir: 'dist',
    // GitHub Pages 是纯静态托管：不生成 sourcemap，减小体积。
    sourcemap: false,
    target: 'es2020',
  },
  server: {
    port: 5173,
    open: false,
  },
}))
