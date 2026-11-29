<script setup lang="ts">
import CodeBlock from './CodeBlock.vue'
import SectionHeading from './SectionHeading.vue'
import { internalsCards, repoUrl } from '../data/content'
</script>

<template>
  <section id="internals" class="section">
    <div class="wrap">
      <SectionHeading
        index="04 / 原理"
        title="内部机制"
        desc="这一节解释「为什么这样判定」。排查异常时，先看这里的规则，再看 -v 输出。"
      />

      <div class="cards">
        <article v-for="card in internalsCards" :key="card.title" class="card internals">
          <span class="tag">{{ card.tag }}</span>
          <h3 class="internals-title">{{ card.title }}</h3>
          <p class="internals-body">{{ card.body }}</p>

          <CodeBlock v-if="card.code" :code="card.code" :label="card.tag.toLowerCase()" />

          <ul v-if="card.points" class="points">
            <li v-for="point in card.points" :key="point">{{ point }}</li>
          </ul>
        </article>
      </div>

      <p class="deep-link">
        想看完整实现：<a :href="`${repoUrl}/tree/main/internal/network`" target="_blank" rel="noreferrer noopener">
          internal/network
        </a>
        （ONVIF 与 RTSP 的协议实现）、
        <a :href="`${repoUrl}/tree/main/internal/functions`" target="_blank" rel="noreferrer noopener">
          internal/functions
        </a>
        （子命令编排）。
      </p>
    </div>
  </section>
</template>

<style scoped>
.cards {
  display: grid;
  gap: 16px;
  grid-template-columns: repeat(auto-fit, minmax(340px, 1fr));
}

.internals {
  display: grid;
  gap: 12px;
  align-content: start;
}

.tag {
  justify-self: start;
  font-family: var(--mono);
  font-size: 0.7rem;
  letter-spacing: 0.12em;
  text-transform: uppercase;
  color: var(--violet);
  border: 1px solid rgba(167, 139, 250, 0.28);
  border-radius: 999px;
  padding: 2px 9px;
}

.internals-title {
  margin: 0;
  font-size: 1.04rem;
  letter-spacing: -0.01em;
}

.internals-body {
  margin: 0;
  font-size: 0.885rem;
  line-height: 1.78;
  color: var(--text-dim);
}

.points {
  margin: 0;
  padding-left: 18px;
  display: grid;
  gap: 4px;
  font-size: 0.83rem;
  color: var(--text-faint);
}

.points li::marker {
  color: var(--cyan);
}

.deep-link {
  margin: 22px 0 0;
  font-size: 0.86rem;
  color: var(--text-faint);
}

@media (max-width: 720px) {
  .cards {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
