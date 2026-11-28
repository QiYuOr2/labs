<script setup lang="ts">
import { ref } from 'vue';
import ScriptOutput from './components/ScriptOutput.vue';
import SegmentControls from './components/SegmentControls.vue';
import ShinkansenMap from './components/ShinkansenMap.vue';
import SpeedAndOptions from './components/SpeedAndOptions.vue';
import { useSimulation } from './composables/useSimulation';
import { SHINKANSEN_LINES } from './data/lines';

const { config, selectLine } = useSimulation();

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
  <div class="app">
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
        <SegmentControls />
        <SpeedAndOptions />
        <ScriptOutput />
      </aside>
    </main>
  </div>
</template>
