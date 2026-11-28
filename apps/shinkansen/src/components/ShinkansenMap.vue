<script setup lang="ts">
import L from 'leaflet';
import { onMounted, onUnmounted, ref, watch } from 'vue';
import { useSimulation } from '../composables/useSimulation';
import { SHINKANSEN_LINES } from '../data/lines';

const { motion, isSimulating, simPos, toggleSimulation, stopSimulation, selectSegment } =
  useSimulation();

const mapEl = ref<HTMLElement | null>(null);
const darkMap = ref(true);

let map: L.Map | null = null;
let darkTiles: L.TileLayer | null = null;
let lightTiles: L.TileLayer | null = null;
let activeLayer: L.LayerGroup | null = null;
let trainMarker: L.Marker | null = null;
let resizeObserver: ResizeObserver | null = null;

function drawAllLines() {
  if (!map) return;
  SHINKANSEN_LINES.forEach((line) => {
    for (let i = 0; i < line.stations.length - 1; i++) {
      const a = line.stations[i];
      const b = line.stations[i + 1];
      L.polyline(
        [
          [a.lat, a.lng],
          [b.lat, b.lng],
        ],
        { color: line.color, weight: 3.5, opacity: 0.65 },
      ).addTo(map!);

      // 透明宽线扩大点击热区（SPEC：weight 16）
      const hit = L.polyline(
        [
          [a.lat, a.lng],
          [b.lat, b.lng],
        ],
        { color: line.color, weight: 16, opacity: 0 },
      ).addTo(map!);
      hit.bindTooltip(`${line.name}：${a.name} — ${b.name}`, {
        sticky: true,
        className: 'station-tooltip',
      });
      hit.on('click', () => {
        selectSegment(line.id, i);
        focusCurrentSegment();
      });
    }

    line.stations.forEach((st) => {
      L.circleMarker([st.lat, st.lng], {
        radius: 3.5,
        color: '#0f172a',
        weight: 1.5,
        fillColor: '#f8fafc',
        fillOpacity: 0.9,
      })
        .bindTooltip(`${st.name} (${line.name})`, { className: 'station-tooltip' })
        .addTo(map!);
    });
  });
}

function updateActiveOverlay() {
  if (!map || !activeLayer) return;
  const m = motion.value;
  activeLayer.clearLayers();

  L.polyline(
    [
      [m.from.lat, m.from.lng],
      [m.to.lat, m.to.lng],
    ],
    { color: '#38bdf8', weight: 6, opacity: 0.95 },
  ).addTo(activeLayer);

  L.circleMarker([m.from.lat, m.from.lng], {
    radius: 6,
    color: '#fff',
    weight: 2,
    fillColor: '#22c55e',
    fillOpacity: 1,
  })
    .bindTooltip(`起点站：${m.from.name}`, { className: 'station-tooltip' })
    .addTo(activeLayer);

  L.circleMarker([m.to.lat, m.to.lng], {
    radius: 6,
    color: '#fff',
    weight: 2,
    fillColor: '#f43f5e',
    fillOpacity: 1,
  })
    .bindTooltip(`终点站：${m.to.name}`, { className: 'station-tooltip' })
    .addTo(activeLayer);

  // 区间中点的方向箭头，按航向角旋转
  const midLat = (m.from.lat + m.to.lat) / 2;
  const midLng = (m.from.lng + m.to.lng) / 2;
  L.marker([midLat, midLng], {
    interactive: false,
    icon: L.divIcon({
      className: '',
      html: `<div class="direction-arrow" style="transform: rotate(${Math.round(m.headingDeg)}deg)">▲</div>`,
      iconSize: [18, 18],
      iconAnchor: [9, 9],
    }),
  }).addTo(activeLayer);

  const pos = simPos.value ?? { lat: m.startLat, lng: m.startLng };
  trainMarker = L.marker([pos.lat, pos.lng], {
    icon: L.divIcon({
      className: '',
      html: '<div class="train-marker">▶</div>',
      iconSize: [28, 28],
      iconAnchor: [14, 14],
    }),
  }).addTo(activeLayer);
}

function focusCurrentSegment() {
  if (!map) return;
  const m = motion.value;
  map.fitBounds(
    [
      [m.from.lat, m.from.lng],
      [m.to.lat, m.to.lng],
    ],
    { padding: [50, 50], maxZoom: 12 },
  );
}

function fitJapan() {
  map?.setView([36.2, 137.8], 6);
}

function toggleBasemap() {
  if (!map || !darkTiles || !lightTiles) return;
  darkMap.value = !darkMap.value;
  if (darkMap.value) {
    map.removeLayer(lightTiles);
    darkTiles.addTo(map);
  } else {
    map.removeLayer(darkTiles);
    lightTiles.addTo(map);
  }
}

function resetSimulation() {
  stopSimulation();
  updateActiveOverlay();
}

onMounted(() => {
  if (!mapEl.value) return;
  map = L.map(mapEl.value, { zoomControl: false }).setView([35.56, 139.68], 10);
  L.control.zoom({ position: 'topright' }).addTo(map);

  darkTiles = L.tileLayer('https://{s}.basemaps.cartocdn.com/dark_all/{z}/{x}/{y}{r}.png', {
    attribution: '&copy; OpenStreetMap &copy; CARTO',
    maxZoom: 18,
  });
  lightTiles = L.tileLayer(
    'https://{s}.basemaps.cartocdn.com/rastertiles/voyager/{z}/{x}/{y}{r}.png',
    { attribution: '&copy; OpenStreetMap &copy; CARTO', maxZoom: 18 },
  );
  darkTiles.addTo(map);
  activeLayer = L.layerGroup().addTo(map);

  drawAllLines();
  updateActiveOverlay();
  focusCurrentSegment();

  // SPEC 踩坑：容器尺寸变化时必须 invalidateSize
  resizeObserver = new ResizeObserver(() => map?.invalidateSize());
  resizeObserver.observe(mapEl.value);
  setTimeout(() => map?.invalidateSize(), 200);
});

onUnmounted(() => {
  resizeObserver?.disconnect();
  map?.remove();
  map = null;
});

watch(motion, updateActiveOverlay);
watch(simPos, (pos) => {
  if (pos && trainMarker) trainMarker.setLatLng([pos.lat, pos.lng]);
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
