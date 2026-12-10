<script setup lang="ts">
import { ref } from 'vue';
import { useSimulation } from '../composables/useSimulation';
import { scriptFileName } from '../lib/script';

const { generatedScript, motion, googleMapsHref } = useSimulation();

// 脚本默认折叠，点小按钮展开（移动端 sheet 里尤其占地方）
const expanded = ref(false);
const copied = ref(false);
let copiedTimer: ReturnType<typeof setTimeout> | null = null;

async function copyScript() {
  try {
    await navigator.clipboard.writeText(generatedScript.value);
  } catch {
    // 非安全上下文等 clipboard 不可用时，退回 execCommand
    const ta = document.createElement('textarea');
    ta.value = generatedScript.value;
    document.body.appendChild(ta);
    ta.select();
    document.execCommand('copy');
    ta.remove();
  }
  copied.value = true;
  if (copiedTimer) clearTimeout(copiedTimer);
  copiedTimer = setTimeout(() => (copied.value = false), 1500);
}

function downloadScript() {
  const blob = new Blob([generatedScript.value], {
    type: 'application/javascript;charset=utf-8',
  });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = scriptFileName(motion.value);
  a.click();
  URL.revokeObjectURL(url);
}
</script>

<template>
  <div class="card script-card">
    <div class="card-head script-head">
      <button
        class="btn btn-ghost"
        type="button"
        :aria-expanded="expanded"
        title="控制台模拟脚本"
        @click="expanded = !expanded"
      >
        {{ expanded ? '收起 ▴' : '脚本 ▾' }}
      </button>
    </div>

    <div v-show="expanded" class="script-body">
      <div class="output-actions">
        <a
          class="btn"
          :href="googleMapsHref"
          target="_blank"
          rel="noopener noreferrer"
          title="按当前坐标在 Google 地图中查看"
        >
          谷歌地图 ↗
        </a>
        <button class="btn" type="button" @click="downloadScript">下载 .js</button>
        <button class="btn btn-emerald" type="button" @click="copyScript">
          {{ copied ? '已复制 ✓' : '复制脚本' }}
        </button>
      </div>

      <!-- 纯文本渲染，禁止正则高亮拼 HTML（SPEC 踩坑 3） -->
      <pre class="code-box"><code>{{ generatedScript }}</code></pre>
    </div>
  </div>
</template>
