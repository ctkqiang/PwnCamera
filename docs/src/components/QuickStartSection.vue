<script setup lang="ts">
import CodeBlock from './CodeBlock.vue'
import SectionHeading from './SectionHeading.vue'
import { quickStart } from '../data/content'
</script>

<template>
  <section id="start" class="section">
    <div class="wrap">
      <SectionHeading
        index="02 / 快速开始"
        title="四条命令覆盖大多数现场"
        desc="不需要先读完整手册：从发现到拉流，按下面顺序跑即可。"
      />

      <ol class="steps">
        <li v-for="(step, index) in quickStart" :key="step.title" class="step">
          <div class="step-head">
            <span class="step-index">{{ String(index + 1).padStart(2, '0') }}</span>
            <h3 class="step-title">{{ step.title }}</h3>
          </div>

          <CodeBlock :code="step.code" label="shell" />

          <p class="step-desc">{{ step.desc }}</p>
        </li>
      </ol>

      <div class="callout start-tip">
        <span aria-hidden="true">!</span>
        <span>
          <code>pwncamera 192.168.1.10</code> 等价于 <code>pwncamera scan 192.168.1.10</code>；
          所有子命令都支持 <code>--help</code>，例如 <code>pwncamera scan --help</code>。
        </span>
      </div>
    </div>
  </section>
</template>

<style scoped>
.steps {
  display: grid;
  gap: 16px;
  margin: 0;
  padding: 0;
  list-style: none;
  counter-reset: step;
}

.step {
  display: grid;
  gap: 12px;
  padding: clamp(16px, 2.4vw, 22px);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: linear-gradient(180deg, var(--panel), var(--bg-soft));
}

.step-head {
  display: flex;
  align-items: baseline;
  gap: 12px;
}

.step-index {
  font-family: var(--mono);
  font-size: 0.82rem;
  color: var(--cyan);
  border: 1px solid rgba(46, 230, 214, 0.25);
  border-radius: 6px;
  padding: 1px 7px;
}

.step-title {
  margin: 0;
  font-size: 1.02rem;
}

.step-desc {
  margin: 0;
  font-size: 0.885rem;
  color: var(--text-dim);
  max-width: 80ch;
}

.start-tip {
  margin-top: 18px;
  align-items: baseline;
}

.start-tip code {
  color: #fde68a;
}

@media (min-width: 900px) {
  .steps {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
