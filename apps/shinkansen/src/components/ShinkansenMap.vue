<script setup lang="ts">
import type { Feature, FeatureCollection } from 'geojson';
import {
  LngLatBounds,
  Map as MlMap,
  Marker,
  NavigationControl,
  Popup,
  type GeoJSONSource,
} from 'maplibre-gl';
import { onMounted, onUnmounted, ref, watch } from 'vue';
import { useSimulation } from '../composables/useSimulation';
import { SHINKANSEN_LINES } from '../data/lines';
import tracksData from '../data/tracks.json';
import {
  BASEMAP_STYLES,
  coverOutsideJapan,
  ensureMapWorker,
  preferCjkLabels,
  simplifyBasemap,
  type BasemapName,
} from '../lib/basemap';

const { config, motion, isSimulating, simPos, toggleSimulation, stopSimulation, selectSegment } =
  useSimulation();

// ---- 实轨道折线（OSM 数据离线处理，见 src/data/tracks.json；按线路正序存放） ----
type LngLat = [number, number];
const TRACKS = tracksData as unknown as Record<string, LngLat[][]>;

/** 取某区间的轨道折线（已按行驶方向定向）；缺失时退回站间直线 */
function segmentPath(lineId: string, segmentIndex: number, reversed: boolean): LngLat[] {
  const line = SHINKANSEN_LINES.find((l) => l.id === lineId);
  const seg = TRACKS[lineId]?.[segmentIndex];
  if (!line || !seg) {
    const a = line?.stations[segmentIndex];
    const b = line?.stations[segmentIndex + 1];
    if (!a || !b) return [];
    return reversed
      ? [
          [b.lng, b.lat],
          [a.lng, a.lat],
        ]
      : [
          [a.lng, a.lat],
          [b.lng, b.lat],
        ];
  }
  return reversed ? [...seg].reverse() : seg;
}

function currentPath(): LngLat[] {
  return segmentPath(config.lineId, config.segmentIndex, config.isReversed);
}

function pathLengths(path: LngLat[]): number[] {
  const cum = [0];
  for (let i = 1; i < path.length; i++) {
    const [x1, y1] = path[i - 1];
    const [x2, y2] = path[i];
    const dx = (x2 - x1) * 111320 * Math.cos((((y1 + y2) / 2) * Math.PI) / 180);
    const dy = (y2 - y1) * 110540;
    cum.push(cum[i - 1] + Math.hypot(dx, dy));
  }
  return cum;
}

/** 按弧长比例取折线上的点 */
function pointAtRatio(path: LngLat[], ratio: number): LngLat {
  if (path.length === 0) return [0, 0];
  if (path.length === 1) return path[0];
  const cum = pathLengths(path);
  const target = cum[cum.length - 1] * Math.min(1, Math.max(0, ratio));
  let i = 1;
  while (i < cum.length - 1 && cum[i] < target) i++;
  const segLen = cum[i] - cum[i - 1] || 1;
  const t = (target - cum[i - 1]) / segLen;
  const [x1, y1] = path[i - 1];
  const [x2, y2] = path[i];
  return [x1 + (x2 - x1) * t, y1 + (y2 - y1) * t];
}

/** 折线某比例处的方位角（度，0=北，顺时针），供方向箭头旋转 */
function bearingAtRatio(path: LngLat[], ratio: number): number {
  if (path.length < 2) return 0;
  const a = pointAtRatio(path, Math.max(0, ratio - 0.02));
  const b = pointAtRatio(path, Math.min(1, ratio + 0.02));
  const dx = (b[0] - a[0]) * Math.cos((a[1] * Math.PI) / 180);
  const dy = b[1] - a[1];
  return (Math.atan2(dx, dy) * 180) / Math.PI;
}

/** 把直线插值的模拟位置投影成轨道弧长比例（脚本语义不变，标记贴轨道走） */
function ratioOfPos(pos: { lat: number; lng: number }): number {
  const m = motion.value;
  const dx = m.to.lng - m.from.lng;
  const dy = m.to.lat - m.from.lat;
  const denom = dx * dx + dy * dy || 1;
  const t = ((pos.lng - m.from.lng) * dx + (pos.lat - m.from.lat) * dy) / denom;
  return Math.min(1, Math.max(0, t));
}

const mapEl = ref<HTMLElement | null>(null);
const basemap = ref<BasemapName>('liberty');

let map: MlMap | null = null;
let trainMarker: Marker | null = null;
let arrowMarker: Marker | null = null;
let hoverPopup: Popup | null = null;

const SEGMENTS_SOURCE = 'segments';
const STATIONS_SOURCE = 'stations';
const ACTIVE_SOURCE = 'active-segment';

function segmentsGeoJSON(): FeatureCollection {
  const features: Feature[] = [];
  SHINKANSEN_LINES.forEach((line) => {
    for (let i = 0; i < line.stations.length - 1; i++) {
      const a = line.stations[i];
      const b = line.stations[i + 1];
      features.push({
        type: 'Feature',
        properties: {
          lineId: line.id,
          segmentIndex: i,
          color: line.color,
          label: `${line.name}：${a.name} — ${b.name}`,
        },
        geometry: {
          type: 'LineString',
          coordinates: segmentPath(line.id, i, false),
        },
      });
    }
  });
  return { type: 'FeatureCollection', features };
}

function stationsGeoJSON(): FeatureCollection {
  const features: Feature[] = [];
  SHINKANSEN_LINES.forEach((line) => {
    line.stations.forEach((st) => {
      features.push({
        type: 'Feature',
        properties: { label: `${st.name} (${line.name})` },
        geometry: { type: 'Point', coordinates: [st.lng, st.lat] },
      });
    });
  });
  return { type: 'FeatureCollection', features };
}

function activeGeoJSON(): FeatureCollection {
  const m = motion.value;
  return {
    type: 'FeatureCollection',
    features: [
      {
        type: 'Feature',
        properties: { kind: 'line' },
        geometry: {
          type: 'LineString',
          coordinates: currentPath(),
        },
      },
      {
        type: 'Feature',
        properties: { kind: 'from', label: `起点站：${m.from.name}` },
        geometry: { type: 'Point', coordinates: [m.from.lng, m.from.lat] },
      },
      {
        type: 'Feature',
        properties: { kind: 'to', label: `终点站：${m.to.name}` },
        geometry: { type: 'Point', coordinates: [m.to.lng, m.to.lat] },
      },
    ],
  };
}

function addAppLayers() {
  if (!map) return;
  // 底图只留最低限度的标识，地名优先中日文（tabi 同款处理）
  simplifyBasemap(map);
  preferCjkLabels(map);
  // 先铺日本国外遮罩，自有图层都画在它上面
  coverOutsideJapan(map);
  if (!map.getSource(SEGMENTS_SOURCE)) {
    map.addSource(SEGMENTS_SOURCE, { type: 'geojson', data: segmentsGeoJSON() });
  }
  if (!map.getSource(STATIONS_SOURCE)) {
    map.addSource(STATIONS_SOURCE, { type: 'geojson', data: stationsGeoJSON() });
  }
  if (!map.getSource(ACTIVE_SOURCE)) {
    map.addSource(ACTIVE_SOURCE, { type: 'geojson', data: activeGeoJSON() });
  }

  if (!map.getLayer('segments-line')) {
    map.addLayer({
      id: 'segments-line',
      type: 'line',
      source: SEGMENTS_SOURCE,
      paint: {
        'line-color': ['get', 'color'],
        'line-width': 3.5,
        'line-opacity': 0.65,
      },
    });
  }
  // 透明宽线扩大点击热区（SPEC：weight 16）
  if (!map.getLayer('segments-hit')) {
    map.addLayer({
      id: 'segments-hit',
      type: 'line',
      source: SEGMENTS_SOURCE,
      paint: {
        'line-color': '#000000',
        'line-width': 16,
        'line-opacity': 0,
      },
    });
  }
  if (!map.getLayer('stations-dot')) {
    map.addLayer({
      id: 'stations-dot',
      type: 'circle',
      source: STATIONS_SOURCE,
      paint: {
        'circle-radius': 3.5,
        'circle-color': '#f8fafc',
        'circle-opacity': 0.9,
        'circle-stroke-color': '#0f172a',
        'circle-stroke-width': 1.5,
      },
    });
  }
  if (!map.getLayer('active-line')) {
    map.addLayer({
      id: 'active-line',
      type: 'line',
      source: ACTIVE_SOURCE,
      filter: ['==', ['get', 'kind'], 'line'],
      paint: {
        'line-color': '#38bdf8',
        'line-width': 6,
        'line-opacity': 0.95,
      },
    });
  }
  if (!map.getLayer('active-from')) {
    map.addLayer({
      id: 'active-from',
      type: 'circle',
      source: ACTIVE_SOURCE,
      filter: ['==', ['get', 'kind'], 'from'],
      paint: {
        'circle-radius': 6,
        'circle-color': '#22c55e',
        'circle-stroke-color': '#ffffff',
        'circle-stroke-width': 2,
      },
    });
  }
  if (!map.getLayer('active-to')) {
    map.addLayer({
      id: 'active-to',
      type: 'circle',
      source: ACTIVE_SOURCE,
      filter: ['==', ['get', 'kind'], 'to'],
      paint: {
        'circle-radius': 6,
        'circle-color': '#f43f5e',
        'circle-stroke-color': '#ffffff',
        'circle-stroke-width': 2,
      },
    });
  }
}

/** 标记在地图 load 后创建，先 setLngLat 再 addTo（tabi 的顺序）。 */
function createMarkers() {
  if (!map || trainMarker) return;

  const trainEl = document.createElement('div');
  trainEl.className = 'train-marker';
  trainEl.textContent = '▶';
  trainMarker = new Marker({ element: trainEl }).setLngLat(trackPos()).addTo(map);

  const arrowEl = document.createElement('div');
  arrowEl.className = 'direction-arrow-wrap';
  const inner = document.createElement('span');
  inner.className = 'direction-arrow';
  inner.textContent = '▲';
  arrowEl.appendChild(inner);
  arrowMarker = new Marker({ element: arrowEl })
    .setLngLat(pointAtRatio(currentPath(), 0.5))
    .addTo(map);
  updateMarkers();
}

/** 标记的轨道位置：模拟中按直线进度投影到轨道弧长，静止时落在起点比例处 */
function trackPos(): LngLat {
  const path = currentPath();
  return simPos.value
    ? pointAtRatio(path, ratioOfPos(simPos.value))
    : pointAtRatio(path, config.startRatio);
}

function updateMarkers() {
  if (!map || !trainMarker || !arrowMarker) return;
  const path = currentPath();

  trainMarker.setLngLat(trackPos());

  arrowMarker.setLngLat(pointAtRatio(path, 0.5));
  const inner = arrowMarker.getElement().querySelector<HTMLElement>('.direction-arrow');
  if (inner) inner.style.transform = `rotate(${Math.round(bearingAtRatio(path, 0.5))}deg)`;
}

function updateActiveOverlay() {
  if (!map) return;
  const src = map.getSource(ACTIVE_SOURCE) as GeoJSONSource | undefined;
  src?.setData(activeGeoJSON());
  updateMarkers();
}

function focusCurrentSegment() {
  if (!map) return;
  const m = motion.value;
  // LngLatBounds 的双点构造不做角点归一化，from/to 谁在西南不固定，
  // 必须像 fitJapan 一样用 extend 扩展，否则范围会反掉、相机飞到世界尺度。
  const bounds = new LngLatBounds([m.from.lng, m.from.lat], [m.from.lng, m.from.lat]).extend([
    m.to.lng,
    m.to.lat,
  ]);
  map.resize();
  map.fitBounds(bounds, { padding: 50, maxZoom: 12 });
}

function fitJapan() {
  if (!map) return;
  const bounds = new LngLatBounds([129.5, 31.5], [129.5, 31.5]).extend([142.0, 42.0]);
  map.resize();
  map.fitBounds(bounds, { padding: 24 });
}

function toggleBasemap() {
  if (!map) return;
  basemap.value = basemap.value === 'liberty' ? 'positron' : 'liberty';
  // setStyle 后自有图层会被清掉，style.load 时由监听重新 addAppLayers
  map.setStyle(BASEMAP_STYLES[basemap.value]);
}

function resetSimulation() {
  stopSimulation();
  updateActiveOverlay();
}

onMounted(() => {
  if (!mapEl.value) return;
  ensureMapWorker();
  map = new MlMap({
    container: mapEl.value,
    style: BASEMAP_STYLES[basemap.value],
    center: [139.68, 35.56],
    zoom: 9,
  });
  map.addControl(new NavigationControl(), 'top-right');
  // 移动端：用户开始拖动地图时通知 App 收起底部浮窗（程序化移动不触发 dragstart）
  map.on('dragstart', () => window.dispatchEvent(new Event('shinkansen:mapdrag')));
  map.on('style.load', addAppLayers);
  map.on('load', () => {
    createMarkers();
    focusCurrentSegment();
  });

  map.on('click', 'segments-hit', (e) => {
    const feature = e.features?.[0];
    if (!feature) return;
    const lineId = String(feature.properties?.lineId ?? '');
    const segmentIndex = Number(feature.properties?.segmentIndex ?? 0);
    selectSegment(lineId, segmentIndex);
    focusCurrentSegment();
  });

  map.on('mouseenter', 'segments-hit', () => {
    if (map) map.getCanvas().style.cursor = 'pointer';
  });
  map.on('mouseleave', 'segments-hit', () => {
    if (map) map.getCanvas().style.cursor = '';
    hoverPopup?.remove();
  });
  map.on('mousemove', 'segments-hit', (e) => {
    const feature = e.features?.[0];
    const label = feature?.properties?.label;
    if (!map || typeof label !== 'string') return;
    if (!hoverPopup) {
      hoverPopup = new Popup({
        closeButton: false,
        closeOnClick: false,
        className: 'station-popup',
      });
    }
    hoverPopup.setLngLat(e.lngLat).setText(label).addTo(map);
  });
});

onUnmounted(() => {
  hoverPopup?.remove();
  trainMarker?.remove();
  arrowMarker?.remove();
  map?.remove();
  map = null;
});

watch(motion, updateActiveOverlay);
watch(simPos, (pos) => {
  if (pos && trainMarker) trainMarker.setLngLat(trackPos());
});
</script>

<template>
  <section class="map-wrap">
    <div ref="mapEl" class="map-el"></div>

    <div class="map-badge">
      <span class="badge-pill">
        <span class="badge-dot" :style="{ background: motion.line.color }"></span>
        <span class="badge-line">{{ motion.line.name }}</span>
        <span class="badge-sep">|</span>
        <span class="badge-segment">{{ motion.from.name }} → {{ motion.to.name }}</span>
      </span>
    </div>

    <div class="map-controls">
      <button class="btn btn-emerald" type="button" @click="toggleSimulation">
        {{ isSimulating ? '■ 停止试跑' : '▶ 开始试跑' }}
      </button>
      <button class="btn" type="button" @click="resetSimulation">重置</button>
      <span class="controls-divider"></span>
      <button class="btn" type="button" @click="focusCurrentSegment">聚焦区间</button>
      <button class="btn btn-hide-mobile" type="button" @click="fitJapan">全日本</button>
      <button class="btn btn-hide-mobile" type="button" @click="toggleBasemap">切换底图</button>
    </div>
  </section>
</template>
