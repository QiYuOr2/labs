# Shinkansen GPS Simulator Generator — `qiyuor2/labs` 集成包

本压缩包包含将「新干线 GPS 定位模拟脚本可视化生成器」整理并迁移至 `qiyuor2/labs` 仓库所需的全部材料：可运行交互原型、结构化线路数据、前端重构规格文档、GitHub Actions 部署配置以及目录迁移脚本。

## 压缩包目录说明

```text
labs-shinkansen-gps-starter/
├── README.md                       # 本说明文档（目录规划、Vercel & GitHub Pages 配置指南）
├── docs/
│   └── SPEC.md                     # 前端工程化规格文档（组件拆解、TS 类型、算法公式、踩坑记录）
├── data/
│   └── shinkansen-lines.json       # 6 条日本主要新干线车站坐标数据（可直接 import）
├── prototype/
│   └── index.html                  # 单文件完整交互原型（浏览器直接打开即可运行与参考）
├── ci/
│   ├── pages-static.yml            # GitHub Pages 工作流（静态原型直接发布版）
│   └── pages-frontend-pnpm.yml     # GitHub Pages 工作流（Vite + pnpm 前端工程构建版）
└── scripts/
    └── migrate-labs.sh             # 一键整理 labs 仓库目录结构的辅助脚本
```

## 推荐的 `qiyuor2/labs` 目录结构

将原有 `proxy-rules` 移入 `apps/`，统一按 Monorepo / 多应用方式管理：

```text
qiyuor2/labs/
├── apps/
│   ├── proxy-rules/                # 原有 Vercel 项目（需同步修改 Vercel Root Directory）
│   └── shinkansen-gps/             # 新干线 GPS 模拟器前端项目（部署到 GitHub Pages）
├── .github/
│   └── workflows/
│       └── pages.yml               # 从 ci/ 中二选一复制过来
└── README.md
```

## 快速迁移步骤

### 1. 整理目录结构
在 `qiyuor2/labs` 根目录执行 `scripts/migrate-labs.sh`（或手动运行以下命令）：

```bash
mkdir -p apps/shinkansen-gps .github/workflows
git mv proxy-rules apps/proxy-rules
```

### 2. 更新 Vercel 配置（避免 `proxy-rules` 构建失败）
1. 进入 Vercel 控制台 -> 选择 `proxy-rules` 项目。
2. 前往 **Settings -> General -> Root Directory**。
3. 修改为 `apps/proxy-rules` 并点击 **Save**。

### 3. 配置 GitHub Pages 自动部署
- **如果先放静态原型**：将 `ci/pages-static.yml` 复制为 `.github/workflows/pages.yml`，把 `prototype/index.html` 放到 `apps/shinkansen-gps/index.html`。
- **如果改造成 Vite 前端项目**：将 `ci/pages-frontend-pnpm.yml` 复制为 `.github/workflows/pages.yml`，注意在 `vite.config.ts` 中配置：
  ```ts
  export default defineConfig({
    base: '/labs/', // GitHub Pages 项目站路径；若配置了自定义域名则改为 '/'
  })
  ```
- 最后前往 GitHub 仓库 **Settings -> Pages -> Build and deployment -> Source**，选择 **GitHub Actions**。

推送到 `main` 分支后，等待 Actions 运行变绿，即可通过 `https://qiyuor2.github.io/labs/` 访问。
