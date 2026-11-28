# 前端项目重构规格文档（SPEC）

本文档用于指导将 `prototype/index.html` 重构为标准前端工程（如 Vite + Vue 3 / React + TypeScript + Tailwind/UnoCSS）。

## 1. 核心功能模块

1. **交互式地图模块 (`ShinkansenMap`)**
   - 渲染 `data/shinkansen-lines.json` 中的 6 条新干线线路与车站节点。
   - **区间点击选中**：为相邻两站之间绘制可点击折线（建议叠一层透明宽线 `weight: 16` 扩大移动端/桌面端点击热区）。
   - **当前区间高亮**：高亮当前选中的区间、标注起终点与方向箭头、渲染可移动的列车 Marker。
   - **试跑预览**：按当前时速、更新间隔与方向，定时推进列车位置并在地图上实时更新 Marker。
   - **底图切换**：支持深色/浅色底图切换（如 CartoDB Dark Matter / Voyager / OSM）。

2. **线路与区间控制模块 (`SegmentControls`)**
   - 线路快速筛选标签 & 下拉选择器。
   - 相邻区间下拉选择器（与地图点击双向同步）。
   - **一键反转方向**：切换 `isReversed`（上下行切换，如 `品川 -> 新横滨` 与 `新横滨 -> 品川`）。
   - **起点位置滑块 (`startRatio`: 0% ~ 95%)**：支持在线段任意比例位置出发，避免刚启动就越过终点或落在检测区域外。

3. **速度与高级参数模块 (`SpeedAndOptions`)**
   - 速度滑块（默认 `200 km/h`，范围 `50 ~ 350 km/h`）+ 常用快捷档位（150 / 200 / 285 / 320 km/h）。
   - 实时展示计算结果：`heading`（航向角 + 中文方位）、区间直线距离（km）、起点经纬度。
   - 高级选项（可折叠）：
     - 上报间隔 `intervalMs`（默认 `1000` ms）
     - 定位精度 `accuracy`（默认 `5` m）
     - 自动点击按钮选择器 `autoClickSelector`（默认 `#speed-button`，留空则不注入点击逻辑）
     - 控制台日志频率 `logEveryN`（默认每 `10` 次打印一次）

4. **控制台脚本生成与导出模块 (`ScriptOutput`)**
   - 实时生成可直接粘贴到浏览器 F12 Console 运行的 IIFE 脚本。
   - 支持 **一键复制** 与 **下载 `.js` 文件**。

## 2. TypeScript 数据模型建议

```ts
export interface Station {
  name: string;
  nameJa: string;
  lat: number;
  lng: number;
}

export interface ShinkansenLine {
  id: string;
  name: string;
  nameJa: string;
  color: string;
  maxSpeed: number;
  stations: Station[];
}

export interface SimulationConfig {
  lineId: string;
  segmentIndex: number;   // 0 ~ stations.length - 2
  isReversed: boolean;    // false: 正向 (i -> i+1), true: 反向 (i+1 -> i)
  startRatio: number;     // 0 ~ 0.95
  speedKmh: number;       // km/h
  intervalMs: number;     // 默认 1000
  accuracy: number;       // 默认 5
  autoClickSelector: string; // 默认 "#speed-button"
}

export interface ComputedMotion {
  from: Station;
  to: Station;
  startLat: number;
  startLng: number;
  distanceKm: number;
  headingDeg: number;     // 0 ~ 359
  directionLabel: string; // 如 "朝东北"
  speedMs: number;        // m/s
  dLatPerStep: number;    // 每个 intervalMs 的纬度增量
  dLngPerStep: number;    // 每个 intervalMs 的经度增量
}
```

## 3. 核心数学计算公式

- **球面距离（Haversine）**：计算两站间公里数 `distanceKm`。
- **初始方位角（Bearing）**：
  ```ts
  const y = Math.sin(dLngRad) * Math.cos(lat2Rad);
  const x = Math.cos(lat1Rad) * Math.sin(lat2Rad) - Math.sin(lat1Rad) * Math.cos(lat2Rad) * Math.cos(dLngRad);
  const headingDeg = (Math.atan2(y, x) * 180 / Math.PI + 360) % 360;
  ```
- **单步经纬度步进量 (`dLat`, `dLng`)**：
  ```ts
  const speedMs = speedKmh / 3.6;
  const stepMeters = speedMs * (intervalMs / 1000);
  const rad = (headingDeg * Math.PI) / 180;
  const dLat = (stepMeters * Math.cos(rad)) / 111320;
  const dLng = (stepMeters * Math.sin(rad)) / (111320 * Math.cos((startLat * Math.PI) / 180));
  ```

## 4. 开发踩坑与避坑要点

1. **移动端地图高度塌陷**：
   - Leaflet 容器必须有明确像素或视口高度（如 `h-[46vh] min-h-[340px] lg:h-full`），且父容器加 `relative overflow-hidden`。
   - 组件挂载后与 `ResizeObserver` 触发时务必调用 `map.invalidateSize()`。
2. **悬浮控件遮挡**：
   - 所有地图悬浮工具栏严格放在地图容器内部，使用合理 `z-index`（Leaflet 控件默认最高 `z-index: 1000`），移动端隐藏冗余按钮。
3. **代码区语法高亮防泄漏**：
   - 切勿使用简易正则做 HTML 字符串替换高亮（容易破坏自身插入的 `<span class="...">` 属性导致源码泄露）。
   - 优先直接用纯文本渲染（`textContent` / Vue `{{ code }}` / React `{code}`），如需语法高亮请引入成熟的 `shiki` 或 `highlight.js`。
4. **Vite 部署 GitHub Pages 路径问题**：
   - 若部署在 `https://qiyuor2.github.io/labs/`，务必在 `vite.config.ts` 中设置 `base: '/labs/'`（或在 CI 中通过环境变量注入 `--base=/labs/`）。
