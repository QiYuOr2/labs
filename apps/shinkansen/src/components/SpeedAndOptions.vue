<script setup lang="ts">
import { useSimulation } from '../composables/useSimulation';

const { config, motion, simRatio, currentPos, googleMapsHref } = useSimulation();

const SPEED_PRESETS = [150, 200, 285, 320];

function onSpeedInput(e: Event) {
  config.speedKmh = Number((e.target as HTMLInputElement).value);
}

function onIntervalInput(e: Event) {
  config.intervalMs = Math.max(100, Number((e.target as HTMLInputElement).value) || 1000);
}

function onAccuracyInput(e: Event) {
  config.accuracy = Math.max(1, Number((e.target as HTMLInputElement).value) || 5);
}

function onLogEveryInput(e: Event) {
  config.logEveryN = Math.max(1, Number((e.target as HTMLInputElement).value) || 10);
}

function onSelectorInput(e: Event) {
  config.autoClickSelector = (e.target as HTMLInputElement).value;
}
</script>

<template>
  <div class="card">
    <div class="card-head">
      <h2 class="card-title"><span class="title-bar bar-indigo"></span>速度与模拟参数</h2>
      <span class="speed-label">
        {{ config.speedKmh }} km/h ({{ motion.speedMs.toFixed(1) }} m/s)
      </span>
    </div>

    <input
      class="slider slider-indigo"
      type="range"
      min="50"
      max="350"
      step="5"
      :value="config.speedKmh"
      @input="onSpeedInput"
    />

    <div class="preset-grid">
      <button
        v-for="preset in SPEED_PRESETS"
        :key="preset"
        type="button"
        class="preset-btn"
        :class="{ 'preset-active': config.speedKmh === preset }"
        @click="config.speedKmh = preset"
      >
        {{ preset }} km/h
      </button>
    </div>

    <div class="stat-grid">
      <div class="stat-box">
        <div class="stat-label">航向角 heading</div>
        <div class="stat-value">
          {{ Math.round(motion.headingDeg) }}° {{ motion.directionLabel }}
        </div>
      </div>
      <div class="stat-box">
        <div class="stat-label">区间直线距离</div>
        <div class="stat-value">{{ motion.distanceKm.toFixed(1) }} km</div>
      </div>
      <div class="stat-box">
        <div class="stat-label">{{ simRatio !== null ? '当前坐标' : '起点坐标' }}</div>
        <a
          class="stat-value stat-truncate stat-link"
          :href="googleMapsHref"
          target="_blank"
          rel="noopener noreferrer"
          title="在 Google 地图中查看当前坐标"
        >
          {{ currentPos.lat.toFixed(4) }}, {{ currentPos.lng.toFixed(4) }} ↗
        </a>
      </div>
    </div>

    <details>
      <summary class="advanced-summary">
        高级选项（更新间隔 / 精度 / 自动点击按钮 / 日志频率）
      </summary>
      <div class="grid-2 advanced-body">
        <div>
          <label class="field-label" for="input-interval">上报间隔 (ms)</label>
          <input
            id="input-interval"
            class="field field-mono"
            type="number"
            min="100"
            max="10000"
            step="100"
            :value="config.intervalMs"
            @input="onIntervalInput"
          />
        </div>
        <div>
          <label class="field-label" for="input-accuracy">定位精度 accuracy (m)</label>
          <input
            id="input-accuracy"
            class="field field-mono"
            type="number"
            min="1"
            max="100"
            step="1"
            :value="config.accuracy"
            @input="onAccuracyInput"
          />
        </div>
        <div>
          <label class="field-label" for="input-log-every">日志频率（每 N 次）</label>
          <input
            id="input-log-every"
            class="field field-mono"
            type="number"
            min="1"
            max="1000"
            step="1"
            :value="config.logEveryN"
            @input="onLogEveryInput"
          />
        </div>
        <div>
          <label class="field-label" for="input-selector"> 自动点击选择器（留空则不注入） </label>
          <input
            id="input-selector"
            class="field field-mono"
            type="text"
            placeholder="#speed-button"
            :value="config.autoClickSelector"
            @input="onSelectorInput"
          />
        </div>
      </div>
    </details>
  </div>
</template>
