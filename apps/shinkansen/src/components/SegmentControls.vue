<script setup lang="ts">
import { useSimulation } from '../composables/useSimulation';
import { SHINKANSEN_LINES } from '../data/lines';

const {
  config,
  currentLine,
  motion,
  stopSimulation,
  selectLine,
  selectSegmentIndex,
  reverseDirection,
} = useSimulation();

function onLineChange(e: Event) {
  selectLine((e.target as HTMLSelectElement).value);
}

function onSegmentChange(e: Event) {
  selectSegmentIndex(Number((e.target as HTMLSelectElement).value));
}

function onRatioInput(e: Event) {
  stopSimulation();
  const v = Number((e.target as HTMLInputElement).value);
  config.startRatio = v / 100;
}
</script>

<template>
  <div class="card">
    <div class="card-head">
      <h2 class="card-title"><span class="title-bar bar-blue"></span>线路与区间选择</h2>
      <span class="card-note">与地图点击双向同步</span>
    </div>

    <div class="grid-2">
      <div>
        <label class="field-label" for="select-line">新干线线路</label>
        <select id="select-line" class="field" :value="config.lineId" @change="onLineChange">
          <option v-for="line in SHINKANSEN_LINES" :key="line.id" :value="line.id">
            {{ line.name }}
          </option>
        </select>
      </div>
      <div>
        <label class="field-label" for="select-segment">相邻区间</label>
        <select
          id="select-segment"
          class="field"
          :value="config.segmentIndex"
          @change="onSegmentChange"
        >
          <option v-for="i in currentLine.stations.length - 1" :key="i" :value="i - 1">
            {{ currentLine.stations[i - 1].name }} — {{ currentLine.stations[i].name }}
          </option>
        </select>
      </div>
    </div>

    <div class="direction-row">
      <div>
        <div class="field-label">当前行驶方向</div>
        <div class="direction-text">{{ motion.from.name }} → {{ motion.to.name }}</div>
      </div>
      <button class="btn" type="button" @click="reverseDirection">⇄ 反转方向</button>
    </div>

    <div>
      <div class="slider-head">
        <span>起点在线段上的位置</span>
        <span class="slider-value">{{ Math.round(config.startRatio * 100) }}%</span>
      </div>
      <input
        class="slider slider-sky"
        type="range"
        min="0"
        max="95"
        step="1"
        :value="Math.round(config.startRatio * 100)"
        @input="onRatioInput"
      />
    </div>
  </div>
</template>
