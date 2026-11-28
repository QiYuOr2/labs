<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue';
import ScriptOutput from './components/ScriptOutput.vue';
import SegmentControls from './components/SegmentControls.vue';
import ShinkansenMap from './components/ShinkansenMap.vue';
import SpeedAndOptions from './components/SpeedAndOptions.vue';
import { useSimulation } from './composables/useSimulation';
import { SHINKANSEN_LINES } from './data/lines';

const { config, currentLine, motion, isSimulating, toggleSimulation, selectLine } = useSimulation();

// 移动端底部 sheet：拖动地图时自动收起为一行；点/拖顶部横条展开收起
const sheetCollapsed = ref(false);

function onMapDrag() {
  if (window.innerWidth < 1024) sheetCollapsed.value = true;
}

onMounted(() => window.addEventListener('shinkansen:mapdrag', onMapDrag));
onUnmounted(() => window.removeEventListener('shinkansen:mapdrag', onMapDrag));

let handleStartY: number | null = null;
let handleSwiped = false;

function onHandlePointerDown(e: PointerEvent) {
  handleStartY = e.clientY;
  handleSwiped = false;
  (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
}

function onHandlePointerMove(e: PointerEvent) {
  if (handleStartY === null || handleSwiped) return;
  const dy = e.clientY - handleStartY;
  if (dy < -28) {
    sheetCollapsed.value = false;
    handleSwiped = true;
  } else if (dy > 28) {
    sheetCollapsed.value = true;
    handleSwiped = true;
  }
}

function onHandlePointerUp() {
  if (handleStartY !== null && !handleSwiped) {
    sheetCollapsed.value = !sheetCollapsed.value;
  }
  handleStartY = null;
}

// 主题：index.html 的内联脚本已按 localStorage / 系统偏好设好 data-theme，这里只负责切换
type Theme = 'dark' | 'light';
const theme = ref<Theme>(document.documentElement.dataset.theme === 'light' ? 'light' : 'dark');

function toggleTheme() {
  theme.value = theme.value === 'dark' ? 'light' : 'dark';
  document.documentElement.dataset.theme = theme.value;
  try {
    localStorage.setItem('shinkansen-theme', theme.value);
  } catch {
    // 隐私模式等场景下存不下就算了
  }
}
</script>

<template>
  <div class="app" :class="{ 'sheet-collapsed': sheetCollapsed }">
    <header class="header">
      <div class="header-brand">
        <div class="brand-mark">新幹線</div>
        <div>
          <h1 class="brand-title">新干线 GPS 定位模拟脚本生成器</h1>
          <p class="brand-sub">点击地图任意区间选择行驶方向，实时生成浏览器控制台定位接管脚本</p>
        </div>
      </div>
      <div class="line-pills">
        <button
          v-for="line in SHINKANSEN_LINES"
          :key="line.id"
          type="button"
          class="pill"
          :class="{ 'pill-active': config.lineId === line.id }"
          @click="selectLine(line.id)"
        >
          <span class="pill-dot" :style="{ background: line.color }"></span>
          {{ line.name.replace('新干线', '') }}
        </button>
      </div>
      <button
        type="button"
        class="theme-toggle"
        :title="theme === 'dark' ? '切换到浅色主题' : '切换到深色主题'"
        @click="toggleTheme"
      >
        {{ theme === 'dark' ? '☀' : '☾' }}
      </button>
    </header>

    <main class="workspace">
      <ShinkansenMap />
      <aside class="side">
        <div
          class="sheet-handle"
          role="button"
          :aria-label="sheetCollapsed ? '展开面板' : '收起面板'"
          @pointerdown="onHandlePointerDown"
          @pointermove="onHandlePointerMove"
          @pointerup="onHandlePointerUp"
        ></div>
        <div class="sheet-mini" @click="sheetCollapsed = false">
          <span class="sheet-mini-text">
            <span class="pill-dot" :style="{ background: currentLine.color }"></span>
            {{ currentLine.name }} · {{ motion.from.name }} → {{ motion.to.name }} ·
            {{ config.speedKmh }} km/h
          </span>
          <button type="button" class="btn btn-emerald" @click.stop="toggleSimulation">
            {{ isSimulating ? '■ 停止' : '▶ 试跑' }}
          </button>
        </div>
        <div class="sheet-body">
          <SegmentControls />
          <SpeedAndOptions />
          <ScriptOutput />
        </div>
      </aside>
    </main>
  </div>
</template>
