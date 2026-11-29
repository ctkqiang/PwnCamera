<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'

const props = defineProps<{
  code: string
  label?: string
}>()

const copied = ref(false)
let resetTimer: ReturnType<typeof setTimeout> | undefined

async function copyCode(): Promise<void> {
  // 优先用异步剪贴板；在 http 或旧浏览器里回落到 execCommand。
  try {
    await navigator.clipboard.writeText(props.code)
  } catch {
    const area = document.createElement('textarea')
    area.value = props.code
    area.setAttribute('readonly', '')
    area.style.position = 'fixed'
    area.style.top = '-1000px'
    document.body.appendChild(area)
    area.select()

    try {
      document.execCommand('copy')
    } finally {
      document.body.removeChild(area)
    }
  }

  copied.value = true

  if (resetTimer) {
    clearTimeout(resetTimer)
  }

  resetTimer = setTimeout(() => {
    copied.value = false
  }, 1500)
}

onBeforeUnmount(() => {
  if (resetTimer) {
    clearTimeout(resetTimer)
  }
})
</script>

<template>
  <div class="code">
    <div class="code-bar">
      <span class="code-label">{{ label ?? 'shell' }}</span>

      <button
        type="button"
        class="code-copy"
        :class="{ copied }"
        :aria-label="copied ? '已复制到剪贴板' : '复制代码'"
        @click="copyCode"
      >
        {{ copied ? '已复制' : '复制' }}
      </button>
    </div>

    <pre class="code-body"><code>{{ code }}</code></pre>
  </div>
</template>

<style scoped>
.code {
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: #0a0e13;
  overflow: hidden;
}

.code-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 8px 12px;
  border-bottom: 1px solid var(--border-soft);
  background: rgba(255, 255, 255, 0.015);
}

.code-label {
  font-family: var(--mono);
  font-size: 0.72rem;
  letter-spacing: 0.12em;
  text-transform: uppercase;
  color: var(--text-faint);
}

.code-copy {
  font-family: var(--mono);
  font-size: 0.72rem;
  color: var(--text-dim);
  background: transparent;
  border: 1px solid var(--border);
  border-radius: 6px;
  padding: 3px 9px;
  cursor: pointer;
  transition: color 0.15s ease, border-color 0.15s ease, background 0.15s ease;
}

.code-copy:hover {
  color: var(--cyan);
  border-color: rgba(46, 230, 214, 0.4);
}

.code-copy.copied {
  color: var(--green);
  border-color: rgba(74, 222, 128, 0.45);
  background: rgba(74, 222, 128, 0.08);
}

.code-body {
  margin: 0;
  padding: 14px 16px;
  overflow-x: auto;
  font-family: var(--mono);
  font-size: 0.845rem;
  line-height: 1.75;
  color: #c6d4e3;
  tab-size: 2;
}

.code-body code {
  white-space: pre;
}
</style>
