<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'

import { navItems, repoUrl } from '../data/content'

const activeId = ref<string>('')
const scrolled = ref(false)
const menuOpen = ref(false)

let observer: IntersectionObserver | undefined

// 移动端导航：窄屏把链接收进下拉面板，避免横向滚动把入口藏起来。
function setMenuOpen(open: boolean): void {
  menuOpen.value = open

  // 面板展开时锁住背景滚动，避免手指滑动时页面跟着跑。
  if (typeof document !== 'undefined') {
    document.body.classList.toggle('nav-locked', open)
  }
}

function toggleMenu(): void {
  setMenuOpen(!menuOpen.value)
}

function closeMenu(): void {
  setMenuOpen(false)
}

function handleKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape') {
    closeMenu()
  }
}

function handleResize(): void {
  if (window.innerWidth > 820) {
    closeMenu()
  }
}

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
  window.addEventListener('keydown', handleKeydown)
  window.addEventListener('resize', handleResize, { passive: true })
  handleScroll()
})

onBeforeUnmount(() => {
  observer?.disconnect()
  document.body.classList.remove('nav-locked')
  window.removeEventListener('scroll', handleScroll)
  window.removeEventListener('keydown', handleKeydown)
  window.removeEventListener('resize', handleResize)
})
</script>

<template>
  <header class="nav" :class="{ 'nav-scrolled': scrolled, 'nav-open': menuOpen }">
    <div class="wrap nav-inner">
      <a class="brand" href="#top" aria-label="回到顶部" @click="closeMenu">
        <span class="brand-mark" aria-hidden="true">◉</span>
        <span class="brand-name">pwncamera</span>
        <span class="brand-tag">文档</span>
      </a>

      <nav id="doc-nav" class="nav-links" :class="{ open: menuOpen }" aria-label="文档导航">
        <a
          v-for="item in navItems"
          :key="item.id"
          :href="`#${item.id}`"
          class="nav-link"
          :class="{ active: activeId === item.id }"
          @click="closeMenu"
        >
          {{ item.label }}
        </a>

        <a
          class="nav-link nav-link-gh"
          :href="repoUrl"
          target="_blank"
          rel="noreferrer noopener"
          @click="closeMenu"
        >
          源码仓库 ↗
        </a>
      </nav>

      <div v-if="menuOpen" class="nav-scrim" aria-hidden="true" @click="closeMenu"></div>

      <a class="nav-gh" :href="repoUrl" target="_blank" rel="noreferrer noopener">源码 ↗</a>

      <button
        type="button"
        class="nav-toggle"
        :class="{ open: menuOpen }"
        :aria-expanded="menuOpen"
        aria-controls="doc-nav"
        aria-label="打开或关闭导航"
        @click="toggleMenu"
      >
        <span aria-hidden="true"></span>
        <span aria-hidden="true"></span>
        <span aria-hidden="true"></span>
      </button>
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

/* 桌面不显示折叠按钮与面板内的源码入口。 */
.nav-toggle,
.nav-link-gh {
  display: none;
}

@media (max-width: 820px) {
  .brand-tag,
  .nav-gh {
    display: none;
  }

  .nav-inner {
    gap: 10px;
  }

  .nav-open {
    background: rgba(7, 9, 12, 0.97);
    border-bottom-color: var(--border-soft);
  }

  /* 折叠按钮：三道杠，展开后变 X。 */
  .nav-toggle {
    display: inline-flex;
    flex-direction: column;
    justify-content: center;
    gap: 4px;
    width: 40px;
    height: 40px;
    margin-left: auto;
    padding: 9px;
    border: 1px solid var(--border);
    border-radius: 9px;
    background: rgba(255, 255, 255, 0.02);
    cursor: pointer;
  }

  .nav-toggle span {
    display: block;
    width: 100%;
    height: 2px;
    border-radius: 2px;
    background: var(--text-dim);
    transition: transform 0.18s ease, opacity 0.18s ease;
  }

  .nav-toggle.open span:nth-child(1) {
    transform: translateY(6px) rotate(45deg);
  }

  .nav-toggle.open span:nth-child(2) {
    opacity: 0;
  }

  .nav-toggle.open span:nth-child(3) {
    transform: translateY(-6px) rotate(-45deg);
  }

  /* 下拉面板：整行铺开，纵向排列，超长可滚动。 */
  .nav-links {
    position: absolute;
    top: var(--nav-h);
    left: 0;
    right: 0;
    display: none;
    flex-direction: column;
    align-items: stretch;
    gap: 2px;
    margin: 0;
    padding: 10px clamp(16px, 4vw, 32px) 16px;
    background: rgba(7, 9, 12, 0.98);
    border-bottom: 1px solid var(--border);
    max-height: calc(100vh - var(--nav-h));
    overflow-y: auto;
    overflow-x: hidden;
  }

  .nav-links.open {
    display: flex;
  }

  .nav-links {
    z-index: 2;
  }

  /* header 的 backdrop-filter 会成为 fixed 子元素的包含块，
     这里用 absolute + 100vh 高度，避免遮罩被压进 62px 的导航条里。 */
  .nav-scrim {
    position: absolute;
    top: var(--nav-h);
    right: 0;
    left: 0;
    z-index: 1;
    height: calc(100vh - var(--nav-h));
    background: rgba(0, 0, 0, 0.5);
    backdrop-filter: blur(2px);
  }

  .nav-link {
    padding: 12px 10px;
    font-size: 0.95rem;
    border-radius: 8px;
  }

  .nav-link-gh {
    display: block;
    margin-top: 6px;
    border-top: 1px solid var(--border-soft);
    border-radius: 0;
    color: var(--text-faint);
    font-family: var(--mono);
    font-size: 0.82rem;
  }
}
</style>
