import vue from '@vitejs/plugin-vue';
import { defineConfig } from 'vite-plus';

// 部署目标：https://qiyuor2.github.io/labs/apps/shinkansen/
// GitHub Pages 项目站子路径，资源必须带完整 base，否则会 404。
export default defineConfig({
  base: '/labs/apps/shinkansen/',
  plugins: [vue()],
  // maplibre-gl 本身体积大，单独成块且无法再拆，放宽告警阈值（tabi 同款处理）
  build: { chunkSizeWarningLimit: 2000 },
});
