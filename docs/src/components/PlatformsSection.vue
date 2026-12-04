<script setup lang="ts">
import SectionHeading from './SectionHeading.vue'
import { platforms, securityNotes } from '../data/content'
</script>

<template>
  <section id="platforms" class="section">
    <div class="wrap">
      <SectionHeading
        index="07 / 平台"
        title="平台与安全边界"
        desc="只使用标准库，不依赖 cgo，九个目标都能静态构建；同一份代码在 Termux 上也能直接 go install。"
      />

      <div class="table-scroll table-wide">
        <table>
          <thead>
            <tr>
              <th scope="col">系统</th>
              <th scope="col">构建目标</th>
              <th scope="col">说明</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in platforms" :key="row.os">
              <td class="mono">{{ row.os }}</td>
              <td class="mono targets">{{ row.targets }}</td>
              <td><span class="muted">{{ row.note }}</span></td>
            </tr>
          </tbody>
        </table>
      </div>

      <div class="callout callout-danger security">
        <div>
          <strong>仅限授权测试</strong>
          <ul>
            <li v-for="note in securityNotes" :key="note">{{ note }}</li>
          </ul>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.targets {
  white-space: normal;
  color: var(--text-dim);
}

.security {
  margin-top: 18px;
}

.security strong {
  display: block;
  margin-bottom: 8px;
  color: #fecdd3;
  letter-spacing: 0.04em;
}

.security ul {
  margin: 0;
  padding-left: 18px;
  display: grid;
  gap: 6px;
  font-size: 0.9rem;
  color: #fda4af;
}

.security li::marker {
  color: rgba(251, 113, 133, 0.7);
}
</style>
