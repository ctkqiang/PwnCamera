<script setup lang="ts">
import type { TerminalLine } from '../data/content'

defineProps<{
  lines: TerminalLine[]
  title?: string
}>()
</script>

<template>
  <div class="terminal" role="img" :aria-label="title ?? 'pwncamera 终端输出示例'">
    <div class="terminal-bar">
      <span class="dot dot-red" />
      <span class="dot dot-amber" />
      <span class="dot dot-green" />
      <span class="terminal-title">{{ title ?? 'pwncamera — zsh' }}</span>
    </div>

    <div class="terminal-body">
      <p v-for="(line, index) in lines" :key="index" class="line" :class="`is-${line.kind}`">
        <template v-if="line.kind === 'cmd'">
          <span class="prompt">$</span> <span class="cmd">{{ line.text }}</span>
        </template>
        <template v-else>{{ line.text || ' ' }}</template>
      </p>

      <p class="line is-cursor">
        <span class="prompt">$</span> <span class="cursor" />
      </p>
    </div>
  </div>
</template>

<style scoped>
.terminal {
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: linear-gradient(180deg, #0b1117, #080c10);
  box-shadow: 0 24px 60px rgba(0, 0, 0, 0.45), 0 0 0 1px rgba(46, 230, 214, 0.06) inset;
  overflow: hidden;
}

.terminal-bar {
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 10px 13px;
  border-bottom: 1px solid var(--border-soft);
  background: rgba(255, 255, 255, 0.02);
}

.dot {
  width: 10px;
  height: 10px;
  border-radius: 50%;
}

.dot-red {
  background: #ff5f57;
}

.dot-amber {
  background: #febc2e;
}

.dot-green {
  background: #28c840;
}

.terminal-title {
  margin-left: 8px;
  font-family: var(--mono);
  font-size: 0.72rem;
  color: var(--text-faint);
  letter-spacing: 0.04em;
}

.terminal-body {
  margin: 0;
  padding: 15px 16px 18px;
  font-family: var(--mono);
  font-size: clamp(0.7rem, 1.45vw, 0.815rem);
  line-height: 1.85;
  overflow-x: auto;
}

.line {
  margin: 0;
  white-space: pre;
}

.is-cmd .prompt {
  color: var(--cyan);
  margin-right: 2px;
}

.is-cmd .cmd {
  color: #e8f4ff;
}

.is-info {
  color: var(--cyan);
}

.is-ok {
  color: var(--green);
}

.is-warn {
  color: var(--amber);
}

.is-err {
  color: var(--red);
}

.is-dim {
  color: var(--text-faint);
}

.is-plain {
  color: #b9c7d6;
}

.is-cursor {
  display: flex;
  align-items: center;
  gap: 6px;
}

.cursor {
  display: inline-block;
  width: 8px;
  height: 15px;
  background: var(--cyan);
  animation: blink 1.1s steps(2, start) infinite;
}

@keyframes blink {
  0%,
  49% {
    opacity: 1;
  }

  50%,
  100% {
    opacity: 0;
  }
}
</style>
