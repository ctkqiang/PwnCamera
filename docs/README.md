# pwncamera 文档站

Vue 3 + TypeScript + Vite 构建的静态文档站，部署在 GitHub Pages。
所有正文使用中文；页面不依赖后端，构建产物是纯静态文件。

## 版权

© 2027 哪吒网络安全 · 仅限已授权目标使用。文档站源码与 pwncamera 项目同许可证（GPLv3）。

## 本地开发

```bash
cd docs
npm install
npm run dev        # http://localhost:5173
```

## 构建与预览

```bash
npm run typecheck  # vue-tsc 类型检查
npm run build      # 产物在 docs/dist
npm run preview    # 本地预览构建产物
```

## 部署

仓库内置工作流 [`.github/workflows/pages.yml`](../.github/workflows/pages.yml)：

- 触发条件：推送到 `main` 且改动涉及 `docs/**`，或手动 `workflow_dispatch`；
- 构建：Node 20 + `npm ci` + `npm run build`；
- 发布：`actions/upload-pages-artifact` + `actions/deploy-pages`。

首次启用需要在仓库 **Settings → Pages → Source** 选择 **GitHub Actions**。
站点地址默认是 `https://<用户名>.github.io/PwnCamera/`。

## 自定义 base 路径

`vite.config.ts` 里生产构建默认使用 `/PwnCamera/`，对应项目站点。
如果部署到自定义域名或用户主页，构建时覆盖：

```bash
DOCS_BASE=/ npm run build
```

## 目录结构

```
docs/
├── index.html           # HTML 外壳（中文 lang/meta）
├── package.json
├── tsconfig.json
├── vite.config.ts
├── public/favicon.svg
└── src/
    ├── main.ts
    ├── App.vue
    ├── styles.css       # 设计令牌与全局排版
    ├── env.d.ts
    ├── data/content.ts  # 全部中文文案与结构化数据
    └── components/      # 页面区块组件
```
