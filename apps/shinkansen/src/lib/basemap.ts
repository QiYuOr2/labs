import { setWorkerUrl, type GeoJSONSourceSpecification, type Map } from 'maplibre-gl';
import workerUrl from 'maplibre-gl/dist/maplibre-gl-worker.mjs?worker&url';
import japanArea from '../data/japan-mask.json';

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

/* ---------- 日本国外遮罩（tabi 同款做法，数据直接沿用 tabi 的 japan-mask） ---------- */

const MERCATOR_LIMIT = 85.051129;
const MASK_SOURCE_ID = 'outside-japan';
const MASK_LAYER_ID = 'outside-japan-mask';
/** Liberty 样式里 water 填充的颜色。读不到样式时用它。 */
const SEA_COLOR = '#9ebdff';

type Ring = [number, number][];

function outsideJapanMask(): GeoJSONSourceSpecification['data'] {
  // 外环盖住整个墨卡托范围。挖空的环保持原样。
  const outer: Ring = [
    [-180, -MERCATOR_LIMIT],
    [180, -MERCATOR_LIMIT],
    [180, MERCATOR_LIMIT],
    [-180, MERCATOR_LIMIT],
    [-180, -MERCATOR_LIMIT],
  ];
  // 数据里的环是逆时针，挖洞需要相反方向。
  const holes = (japanArea.coordinates as Ring[][]).map(
    (polygon) => [...polygon[0]].reverse() as Ring,
  );
  return {
    type: 'Feature',
    properties: {},
    geometry: { type: 'Polygon', coordinates: [outer, ...holes] },
  };
}

function seaColor(map: Map): string {
  if (!map.getLayer('water')) return SEA_COLOR;
  const color = map.getPaintProperty('water', 'fill-color');
  return typeof color === 'string' ? color : SEA_COLOR;
}

/**
 * 日本范围以外铺一层与海面同色的不透明填充，盖住底图。
 * 线路、车站和标记画在它上面，不受影响。几何来源见 data/japan-mask-source.txt。
 * 必须在自有图层之前调用（图层按添加顺序叠放）。
 */
export function coverOutsideJapan(map: Map) {
  if (map.getLayer(MASK_LAYER_ID)) return;
  if (!map.getSource(MASK_SOURCE_ID)) {
    map.addSource(MASK_SOURCE_ID, { type: 'geojson', data: outsideJapanMask() });
  }
  map.addLayer({
    id: MASK_LAYER_ID,
    type: 'fill',
    source: MASK_SOURCE_ID,
    paint: { 'fill-color': seaColor(map), 'fill-opacity': 1, 'fill-antialias': false },
  });
}
