<script setup lang="ts">
import { footer, repoUrl } from '../data/content'

const year = new Date().getFullYear()
</script>

<template>
  <footer class="footer">
    <div class="wrap footer-inner">
      <div class="brand-block">
        <p class="brand">
          <span class="mark" aria-hidden="true">◉</span>
          pwncamera
        </p>
        <p class="tagline">{{ footer.tagline }}</p>

        <p class="copyright">
          © {{ year }} {{ footer.copyright }}
          <span class="sep">·</span>
          {{ footer.notice }}
        </p>

        <p class="license">
          <span>{{ footer.license }}</span>
          <span class="sep">·</span>
          <a :href="repoUrl" target="_blank" rel="noreferrer noopener">github.com/ctkqiang/PwnCamera</a>
        </p>
      </div>

      <div v-for="column in footer.columns" :key="column.title" class="link-column">
        <p class="column-title">{{ column.title }}</p>
        <ul>
          <li v-for="link in column.links" :key="link.label">
            <a :href="link.href" :target="link.href.startsWith('http') ? '_blank' : undefined" rel="noreferrer noopener">
              {{ link.label }}
            </a>
          </li>
        </ul>
      </div>
    </div>

    <div class="wrap footer-base">
      <p>© {{ year }} {{ footer.copyright }} · {{ footer.license }}</p>
      <p>{{ footer.builtWith }}</p>
    </div>
  </footer>
</template>

<style scoped>
.footer {
  margin-top: auto;
  border-top: 1px solid var(--border-soft);
  background: linear-gradient(180deg, rgba(15, 20, 27, 0.6), rgba(7, 9, 12, 0.9));
  padding: clamp(32px, 5vw, 52px) 0 26px;
}

.footer-inner {
  display: grid;
  grid-template-columns: minmax(0, 1.6fr) repeat(2, minmax(0, 0.7fr));
  gap: 26px;
  padding-bottom: 26px;
}

.brand {
  margin: 0 0 6px;
  font-family: var(--mono);
  font-size: 1.05rem;
  font-weight: 700;
  color: var(--text);
}

.mark {
  color: var(--red);
  margin-right: 6px;
}

.tagline {
  margin: 0 0 10px;
  color: var(--text-dim);
  font-size: 0.88rem;
}

.copyright {
  margin: 0 0 8px;
  font-size: 0.84rem;
  color: var(--text);
}

.copyright .sep {
  margin: 0 7px;
  color: var(--border);
}

.license {
  margin: 0;
  font-family: var(--mono);
  font-size: 0.78rem;
  color: var(--text-faint);
}

.sep {
  margin: 0 8px;
  color: var(--border);
}

.column-title {
  margin: 0 0 10px;
  font-family: var(--mono);
  font-size: 0.72rem;
  letter-spacing: 0.14em;
  text-transform: uppercase;
  color: var(--text-faint);
}

.link-column ul {
  margin: 0;
  padding: 0;
  list-style: none;
  display: grid;
  gap: 6px;
}

.link-column a {
  color: var(--text-dim);
  font-size: 0.87rem;
}

.link-column a:hover {
  color: var(--cyan);
}

.footer-base {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 8px 20px;
  padding-top: 18px;
  border-top: 1px solid var(--border-soft);
}

.footer-base p {
  margin: 0;
  font-size: 0.76rem;
  color: var(--text-faint);
}

@media (max-width: 780px) {
  .footer-inner {
    grid-template-columns: minmax(0, 1fr);
    gap: 22px;
  }
}
</style>
