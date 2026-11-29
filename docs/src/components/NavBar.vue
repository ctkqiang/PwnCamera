<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'

import { navItems, repoUrl } from '../data/content'

const activeId = ref<string>('')
const scrolled = ref(false)

let observer: IntersectionObserver | undefined

function handleScroll(): void {
  scrolled.value = window.scrollY > 12
}

onMounted(() => {
  // 滚动高亮：以视口上部 35% 为判定线，避免「刚进入视口」就抢焦点。
  observer = new IntersectionObserver(
    (entries) => {
      for (const entry of entries) {
        if (entry.isIntersecting) {
          activeId.value = entry.target.id
        }
      }
    },
    { rootMargin: '-35% 0px -55% 0px', threshold: 0 },
  )

  for (const item of navItems) {
    const element = document.getElementById(item.id)
    if (element) {
      observer.observe(element)
    }
  }

  window.addEventListener('scroll', handleScroll, { passive: true })
  handleScroll()
})

onBeforeUnmount(() => {
  observer?.disconnect()
  window.removeEventListener('scroll', handleScroll)
})
</script>

<template>
  <header class="nav" :class="{ 'nav-scrolled': scrolled }">
    <div class="wrap nav-inner">
      <a class="brand" href="#top" aria-label="回到顶部">
        <span class="brand-mark" aria-hidden="true">◉</span>
        <span class="brand-name">pwncamera</span>
        <span class="brand-tag">文档</span>
      </a>

      <nav class="nav-links" aria-label="文档导航">
        <a
          v-for="item in navItems"
          :key="item.id"
          :href="`#${item.id}`"
          class="nav-link"
          :class="{ active: activeId === item.id }"
        >
          {{ item.label }}
        </a>
      </nav>

      <a class="nav-gh" :href="repoUrl" target="_blank" rel="noreferrer noopener">源码 ↗</a>
    </div>
  </header>
</template>

<style scoped>
.nav {
  position: sticky;
  top: 0;
  z-index: 50;
  height: var(--nav-h);
  backdrop-filter: blur(14px);
  background: rgba(7, 9, 12, 0.55);
  border-bottom: 1px solid transparent;
  transition: background 0.2s ease, border-color 0.2s ease;
}

.nav-scrolled {
  background: rgba(7, 9, 12, 0.86);
  border-bottom-color: var(--border-soft);
}

.nav-inner {
  height: 100%;
  display: flex;
  align-items: center;
  gap: 18px;
}

.brand {
  display: inline-flex;
  align-items: baseline;
  gap: 8px;
  color: var(--text);
  white-space: nowrap;
}

.brand-mark {
  color: var(--red);
  font-size: 0.95rem;
  transform: translateY(1px);
}

.brand-name {
  font-family: var(--mono);
  font-weight: 700;
  font-size: 1rem;
  letter-spacing: -0.01em;
}

.brand-tag {
  font-size: 0.7rem;
  color: var(--text-faint);
  border: 1px solid var(--border);
  border-radius: 999px;
  padding: 1px 7px;
}

.nav-links {
  display: flex;
  align-items: center;
  gap: 4px;
  margin-left: auto;
  overflow-x: auto;
  scrollbar-width: none;
}

.nav-links::-webkit-scrollbar {
  display: none;
}

.nav-link {
  padding: 6px 10px;
  border-radius: 7px;
  color: var(--text-dim);
  font-size: 0.86rem;
  white-space: nowrap;
  transition: color 0.15s ease, background 0.15s ease;
}

.nav-link:hover {
  color: var(--text);
  background: rgba(255, 255, 255, 0.04);
}

.nav-link.active {
  color: var(--cyan);
  background: rgba(46, 230, 214, 0.09);
}

.nav-gh {
  font-family: var(--mono);
  font-size: 0.8rem;
  color: var(--text-dim);
  white-space: nowrap;
}

.nav-gh:hover {
  color: var(--cyan);
}

@media (max-width: 720px) {
  .brand-tag,
  .nav-gh {
    display: none;
  }

  .nav-inner {
    gap: 10px;
  }

  .nav-link {
    padding: 6px 8px;
    font-size: 0.82rem;
  }
}
</style>
