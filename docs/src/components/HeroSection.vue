<script setup lang="ts">
import HeroTerminal from './TerminalDemo.vue'
import { hero, heroTerminal, repoUrl } from '../data/content'
</script>

<template>
  <section id="top" class="hero">
    <div class="wrap hero-inner">
      <div class="hero-copy">
        <p class="eyebrow">
          <span class="eyebrow-dot" aria-hidden="true" />
          {{ hero.eyebrow }}
        </p>

        <h1 class="title">
          <span class="title-name">{{ hero.name }}</span>
          <span class="title-rule" aria-hidden="true" />
          <span class="title-claim">{{ hero.title }}</span>
        </h1>

        <p class="lead">{{ hero.lead }}</p>

        <ul class="badges" aria-label="项目标签">
          <li v-for="badge in hero.badges" :key="badge" class="badge">{{ badge }}</li>
        </ul>

        <div class="actions">
          <a class="btn btn-primary" href="#install">{{ hero.primaryCta }} →</a>
          <a class="btn btn-ghost" href="#commands">{{ hero.secondaryCta }}</a>
          <a class="btn btn-ghost" :href="repoUrl" target="_blank" rel="noreferrer noopener">
            源码仓库 ↗
          </a>
        </div>

        <ul class="meta" aria-label="补充信息">
          <li v-for="item in hero.meta" :key="item">{{ item }}</li>
        </ul>
      </div>

      <div class="hero-demo">
        <HeroTerminal :lines="heroTerminal" title="pwncamera scan — 实际输出节选" />

        <p class="demo-note">
          <span class="demo-note-key">提示</span>
          加 <code>-v</code> 可展开每一步的判定依据；输出宽度随终端自适应。
        </p>
      </div>
    </div>
  </section>
</template>

<style scoped>
.hero {
  padding: clamp(36px, 6vw, 72px) 0 clamp(28px, 4vw, 52px);
}

.hero-inner {
  display: grid;
  grid-template-columns: minmax(0, 1.02fr) minmax(0, 0.98fr);
  gap: clamp(24px, 4vw, 48px);
  align-items: center;
}

.eyebrow {
  display: inline-flex;
  align-items: center;
  gap: 9px;
  margin: 0 0 16px;
  font-family: var(--mono);
  font-size: 0.78rem;
  letter-spacing: 0.14em;
  text-transform: uppercase;
  color: var(--cyan);
}

.eyebrow-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--green);
  box-shadow: 0 0 10px rgba(74, 222, 128, 0.8);
}

.title {
  margin: 0 0 18px;
  display: grid;
  gap: 10px;
}

.title-name {
  font-family: var(--mono);
  font-size: clamp(2.1rem, 5.4vw, 3.35rem);
  font-weight: 700;
  letter-spacing: -0.03em;
  line-height: 1.05;
  background: linear-gradient(100deg, #ffffff 10%, #9ff9f0 55%, #7c8b9c 100%);
  -webkit-background-clip: text;
  background-clip: text;
  color: transparent;
}

.title-rule {
  width: 86px;
  height: 3px;
  border-radius: 2px;
  background: linear-gradient(90deg, var(--red), rgba(214, 40, 57, 0.05));
}

.title-claim {
  font-size: clamp(1.12rem, 2.6vw, 1.42rem);
  font-weight: 600;
  color: #e6eef7;
  letter-spacing: -0.01em;
}

.lead {
  margin: 0 0 22px;
  max-width: 56ch;
  color: var(--text-dim);
  font-size: 1rem;
}

.badges {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin: 0 0 24px;
  padding: 0;
  list-style: none;
}

.actions {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  margin-bottom: 22px;
}

.meta {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 18px;
  margin: 0;
  padding: 0;
  list-style: none;
  font-family: var(--mono);
  font-size: 0.78rem;
  color: var(--text-faint);
}

.meta li {
  position: relative;
}

.meta li + li::before {
  content: "·";
  margin-right: 18px;
  color: var(--border);
}

.demo-note {
  display: flex;
  gap: 8px;
  align-items: baseline;
  margin: 14px 0 0;
  font-size: 0.82rem;
  color: var(--text-faint);
}

.demo-note-key {
  font-family: var(--mono);
  font-size: 0.7rem;
  letter-spacing: 0.1em;
  color: var(--cyan);
  border: 1px solid rgba(46, 230, 214, 0.3);
  border-radius: 5px;
  padding: 1px 6px;
}

.demo-note code {
  color: var(--text-dim);
}

@media (max-width: 980px) {
  .hero-inner {
    grid-template-columns: minmax(0, 1fr);
  }

  .hero-demo {
    order: 2;
  }
}

@media (max-width: 560px) {
  .actions .btn {
    padding: 10px 14px;
    font-size: 0.88rem;
  }
}
</style>
