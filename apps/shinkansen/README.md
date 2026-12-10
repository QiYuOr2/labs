# 新干线 GPS 定位模拟脚本可视化生成器

在地图上点选新干线区间，实时生成可粘贴到浏览器控制台运行的 GPS 定位模拟脚本（IIFE，接管 `navigator.geolocation`）。

已按 `docs/SPEC.md` 重构为 Vite+ + Vue 3 + TypeScript 前端项目，由仓库根目录的 Vite+ 统一管理（依赖走根目录 `pnpm-workspace.yaml` 的 catalog，不要在本目录单独装依赖）。

## 开发

在仓库根目录执行：

```shell
vp install
vp -C apps/shinkansen dev
vp -C apps/shinkansen build
vp -C apps/shinkansen run typecheck
```

## 部署

期望地址：<https://qiyuor2.github.io/labs/apps/shinkansen/>

`vite.config.ts` 已设置 `base: '/labs/apps/shinkansen/'`。GitHub Pages 工作流是 `.github/workflows/pages.yml`（模板原件在 `ci/pages-frontend-pnpm.yml`，改动时两边同步）：构建后把 `dist` 暂存到站点根目录的 `apps/shinkansen/` 下再上传 Pages artifact，这样子路径才与期望地址一致；站点根放一个跳转到本应用的页面。仓库 Pages 的 Source 已设为 GitHub Actions。

## 目录

```text
apps/shinkansen/
├── index.html / vite.config.ts / package.json   # Vite+ Vue 项目入口，base 见上
├── src/
│   ├── App.vue                                  # 顶栏（线路标签）+ 地图 + 右侧面板
│   ├── components/
│   │   ├── ShinkansenMap.vue                    # MapLibre 地图（OpenFreeMap 底图）：区间点击、当前区间高亮、方向箭头、试跑、底图切换
│   │   ├── SegmentControls.vue                  # 线路/区间选择、反转方向、起点位置
│   │   ├── SpeedAndOptions.vue                  # 速度、高级选项、计算结果展示
│   │   └── ScriptOutput.vue                     # 脚本生成、复制、下载 .js
│   ├── composables/useSimulation.ts             # 全局状态与试跑定时器
│   ├── lib/motion.ts                            # Haversine 距离、方位角、单步经纬度增量
│   ├── lib/script.ts                            # 控制台脚本生成（含 openShinkansenMap 谷歌地图跳转）
│   ├── lib/track.ts                             # 实轨道折线插值与谷歌地图链接生成
│   ├── data/lines.ts                            # 导入 data/shinkansen-lines.json
│   └── types.ts                                 # SPEC 第 2 节的 TS 类型
├── data/shinkansen-lines.json                   # 6 条主要新干线、96 站坐标
├── docs/SPEC.md                                 # 前端工程化规格（组件、公式、踩坑）
├── prototype/index.html                         # 重构前的单文件原型，保留作参考
├── ci/                                          # GitHub Pages 工作流模板原件（正式文件在仓库根 .github/workflows/pages.yml）
└── scripts/migrate-labs.sh                      # 集成包附带的目录迁移脚本（proxy-rules 的移动已在本仓库完成，见 apps/proxy-rules）
```

## 与原型的对应关系

功能与原型一一对应：6 条线路与车站渲染、区间透明宽线点击热区（weight 16）、当前区间高亮与起终点标注、试跑预览、深色/浅色底图切换、起点位置滑块（0–95%）、速度滑块与快捷档位、高级选项、脚本一键复制与下载。按 SPEC 补充了两点：区间中点的方向箭头，以及高级选项里的日志频率 `logEveryN`（原型为硬编码 10）。
