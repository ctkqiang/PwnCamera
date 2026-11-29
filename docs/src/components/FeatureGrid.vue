<script setup lang="ts">
import SectionHeading from './SectionHeading.vue'
import { features } from '../data/content'
</script>

<template>
  <section id="features" class="section">
    <div class="wrap">
      <SectionHeading
        index="能力"
        title="为什么这样实现"
        desc="每一处取舍都来自现场：摄像头固件只实现规范的一小部分，工具必须自己把边界情况补齐。"
      />

      <ul class="features">
        <li v-for="feature in features" :key="feature.title" class="feature card">
          <span class="feature-icon" aria-hidden="true">{{ feature.icon }}</span>
          <h3 class="feature-title">{{ feature.title }}</h3>
          <p class="feature-body">{{ feature.body }}</p>
        </li>
      </ul>
    </div>
  </section>
</template>

<style scoped>
.features {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(250px, 1fr));
  gap: 14px;
  margin: 0;
  padding: 0;
  list-style: none;
}

.feature {
  display: grid;
  gap: 8px;
  align-content: start;
  transition: border-color 0.18s ease, transform 0.18s ease;
}

.feature:hover {
  transform: translateY(-2px);
}

.feature-icon {
  font-family: var(--mono);
  font-size: 1.05rem;
  color: var(--cyan);
  width: 34px;
  height: 34px;
  display: grid;
  place-items: center;
  border-radius: 9px;
  border: 1px solid rgba(46, 230, 214, 0.22);
  background: rgba(46, 230, 214, 0.06);
}

.feature-title {
  margin: 0;
  font-size: 1rem;
  letter-spacing: -0.01em;
}

.feature-body {
  margin: 0;
  font-size: 0.885rem;
  line-height: 1.75;
  color: var(--text-dim);
}
</style>
