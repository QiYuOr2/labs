import { computed, onUnmounted, reactive, ref } from 'vue';
import { SHINKANSEN_LINES } from '../data/lines';
import { computeMotion } from '../lib/motion';
import { buildScript } from '../lib/script';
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
const simPos = ref<{ lat: number; lng: number } | null>(null);
let simTimer: ReturnType<typeof setInterval> | null = null;

const currentLine = computed(
  () => SHINKANSEN_LINES.find((l) => l.id === config.lineId) ?? SHINKANSEN_LINES[0],
);

const motion = computed(() => computeMotion(currentLine.value, config));

const generatedScript = computed(() => buildScript(motion.value, config));

function stopSimulation() {
  if (simTimer) clearInterval(simTimer);
  simTimer = null;
  isSimulating.value = false;
  simPos.value = null;
}

function toggleSimulation() {
  if (isSimulating.value) {
    stopSimulation();
    return;
  }
  const m = motion.value;
  isSimulating.value = true;
  simPos.value = { lat: m.startLat, lng: m.startLng };
  simTimer = setInterval(
    () => {
      if (!simPos.value) return;
      const cur = motion.value;
      simPos.value = {
        lat: simPos.value.lat + cur.dLatPerStep,
        lng: simPos.value.lng + cur.dLngPerStep,
      };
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
    generatedScript,
    isSimulating,
    simPos,
    stopSimulation,
    toggleSimulation,
    selectLine,
    selectSegment,
    selectSegmentIndex,
    reverseDirection,
  };
}
