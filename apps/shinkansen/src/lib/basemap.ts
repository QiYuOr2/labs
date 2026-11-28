import { setWorkerUrl } from 'maplibre-gl';
import workerUrl from 'maplibre-gl/dist/maplibre-gl-worker.mjs?worker&url';

/**
 * 底图与 tabi（QiYuOr2/tabi）同款：OpenFreeMap 矢量样式，无 key。
 * 之前用的 CARTO basemaps 已改为必须 API key，未授权时只返回
 * “API KEY REQUIRED”占位图，所以底图看起来没有任何数据。
 */
export const BASEMAP_STYLES = {
  liberty: 'https://tiles.openfreemap.org/styles/liberty',
  positron: 'https://tiles.openfreemap.org/styles/positron',
} as const;

export type BasemapName = keyof typeof BASEMAP_STYLES;

let workerReady = false;

/** Vite 下把 MapLibre worker 指到打包后的 URL，避免运行时找不到 worker（tabi 同款处理）。 */
export function ensureMapWorker() {
  if (workerReady) return;
  setWorkerUrl(workerUrl);
  workerReady = true;
}
