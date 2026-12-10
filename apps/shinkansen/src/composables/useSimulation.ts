import { computed, onUnmounted, reactive, ref } from 'vue';
import { SHINKANSEN_LINES } from '../data/lines';
import { computeMotion } from '../lib/motion';
import { buildScript } from '../lib/script';
import {
  googleMapsUrl,
  pointAtRatio,
  ratioOfPos,
  segmentPath,
  type LatLng,
} from '../lib/track';
import type { SimulationConfig } from '../types';

// 与原型一致的默认状态：东海道新干线 品川 — 新横滨
const config = reactive<SimulationConfig>({
  lineId: 'tokaido',
  segmentIndex: 1,
  isReversed: false,
  startRatio: 0.1,
  speedKmh: 200,
  intervalMs: 1000,
  accuracy: 5,
  autoClickSelector: '#speed-button',
  logEveryN: 10,
});

const isSimulating = ref(false);
const simPos = ref<LatLng | null>(null);
let simTimer: ReturnType<typeof setInterval> | null = null;

const currentLine = computed(
  () => SHINKANSEN_LINES.find((l) => l.id === config.lineId) ?? SHINKANSEN_LINES[0],
);

const motion = computed(() => computeMotion(currentLine.value, config));

/** 列车当前在实轨道上的坐标：试跑/暂停时按进度投影，静止时落在起点比例处 */
const currentPos = computed<LatLng>(() => {
  const path = segmentPath(config.lineId, config.segmentIndex, config.isReversed);
  const m = motion.value;
  const ratio = simPos.value ? ratioOfPos(simPos.value, m.from, m.to) : config.startRatio;
  const [lng, lat] = pointAtRatio(path, ratio);
  return { lat, lng };
});

const googleMapsHref = computed(() => googleMapsUrl(currentPos.value.lat, currentPos.value.lng));

const generatedScript = computed(() => buildScript(motion.value, config, currentPos.value));

/** 暂停试跑：停掉定时器但保留当前位置，便于复制当前坐标对应的脚本或跳转地图 */
function pauseSimulation() {
  if (simTimer) clearInterval(simTimer);
  simTimer = null;
  isSimulating.value = false;
}

/** 停止并重置回起点 */
function stopSimulation() {
  pauseSimulation();
  simPos.value = null;
}

function toggleSimulation() {
  if (isSimulating.value) {
    pauseSimulation();
    return;
  }
  const m = motion.value;
  isSimulating.value = true;
  if (!simPos.value || ratioOfPos(simPos.value, m.from, m.to) >= 1) {
    simPos.value = { lat: m.startLat, lng: m.startLng };
  }
  simTimer = setInterval(
    () => {
      if (!simPos.value) return;
      const cur = motion.value;
      const next = {
        lat: simPos.value.lat + cur.dLatPerStep,
        lng: simPos.value.lng + cur.dLngPerStep,
      };
      simPos.value = next;
      if (ratioOfPos(next, cur.from, cur.to) >= 1) {
        pauseSimulation();
      }
    },
    Math.max(100, config.intervalMs),
  );
}

function selectLine(lineId: string) {
  stopSimulation();
  config.lineId = lineId;
  config.segmentIndex = 0;
}

function selectSegment(lineId: string, segmentIndex: number) {
  stopSimulation();
  config.lineId = lineId;
  config.segmentIndex = segmentIndex;
}

function selectSegmentIndex(segmentIndex: number) {
  stopSimulation();
  config.segmentIndex = segmentIndex;
}

function reverseDirection() {
  stopSimulation();
  config.isReversed = !config.isReversed;
}

export function useSimulation() {
  onUnmounted(stopSimulation);
  return {
    config,
    currentLine,
    motion,
    currentPos,
    googleMapsHref,
    generatedScript,
    isSimulating,
    simPos,
    pauseSimulation,
    stopSimulation,
    toggleSimulation,
    selectLine,
    selectSegment,
    selectSegmentIndex,
    reverseDirection,
  };
}
