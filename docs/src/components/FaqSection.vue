<script setup lang="ts">
import SectionHeading from './SectionHeading.vue'
import { faqs } from '../data/content'
</script>

<template>
  <section id="faq" class="section">
    <div class="wrap">
      <SectionHeading
        index="07 / 常见问题"
        title="现场问题速查"
        desc="按「症状 → 原因 → 处置」组织，排查时先对照这里的判定规则。"
      />

      <div class="faq">
        <details v-for="(item, index) in faqs" :key="item.question" class="item">
          <summary class="question">
            <span class="index">{{ String(index + 1).padStart(2, '0') }}</span>
            <span class="text">{{ item.question }}</span>
            <span class="chevron" aria-hidden="true">+</span>
          </summary>

          <p class="answer">{{ item.answer }}</p>
        </details>
      </div>
    </div>
  </section>
</template>

<style scoped>
.faq {
  display: grid;
  gap: 10px;
}

.item {
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
  background: var(--panel);
  overflow: hidden;
  transition: border-color 0.15s ease;
}

.item[open] {
  border-color: rgba(46, 230, 214, 0.28);
}

.question {
  display: flex;
  align-items: baseline;
  gap: 12px;
  padding: 14px 16px;
  cursor: pointer;
  list-style: none;
  font-size: 0.95rem;
}

.question::-webkit-details-marker {
  display: none;
}

.index {
  font-family: var(--mono);
  font-size: 0.76rem;
  color: var(--cyan);
  opacity: 0.85;
}

.text {
  flex: 1;
}

.chevron {
  font-family: var(--mono);
  color: var(--text-faint);
  transition: transform 0.18s ease, color 0.18s ease;
}

.item[open] .chevron {
  transform: rotate(45deg);
  color: var(--cyan);
}

.answer {
  margin: 0;
  padding: 0 16px 16px 42px;
  color: var(--text-dim);
  font-size: 0.89rem;
  line-height: 1.8;
}

@media (max-width: 560px) {
  .answer {
    padding-left: 16px;
  }
}
</style>
