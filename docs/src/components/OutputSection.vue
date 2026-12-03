<script setup lang="ts">
import SectionHeading from './SectionHeading.vue'
import { prefixRows, rtspStatusRows, widthRows } from '../data/content'
</script>

<template>
  <section id="output" class="section">
    <div class="wrap">
      <SectionHeading
        index="06 / 输出"
        title="读懂输出"
        desc="前缀语义固定、步骤编号稳定、排版随终端宽度自适应——这三点让输出既适合人读，也适合脚本消费。"
      />

      <div class="output-grid">
        <article class="card block">
          <h3 class="block-title">前缀语义</h3>
          <div class="table-scroll table-wide">
            <table>
              <thead>
                <tr>
                  <th scope="col">前缀</th>
                  <th scope="col">含义</th>
                  <th scope="col">典型场景</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="row in prefixRows" :key="row.symbol">
                  <td class="mono prefix">{{ row.symbol }}</td>
                  <td>{{ row.label }}</td>
                  <td><span class="muted">{{ row.desc }}</span></td>
                </tr>
              </tbody>
            </table>
          </div>
        </article>

        <article class="card block">
          <h3 class="block-title">RTSP 状态码判定</h3>
          <div class="table-scroll table-wide">
            <table>
              <thead>
                <tr>
                  <th scope="col">状态</th>
                  <th scope="col">判定</th>
                  <th scope="col">下一步</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="row in rtspStatusRows" :key="row.code">
                  <td class="mono">{{ row.code }}</td>
                  <td>{{ row.meaning }}</td>
                  <td><span class="muted">{{ row.note }}</span></td>
                </tr>
              </tbody>
            </table>
          </div>
        </article>
      </div>

      <article class="card block block-wide">
        <h3 class="block-title">屏幕宽度与排版</h3>
        <p class="block-note">
          宽度取自 <code>COLUMNS</code> 环境变量或终端实际列数。想固定宽度（截图、CI 日志）：
          <code>COLUMNS=72 pwncamera help</code>。
        </p>

        <div class="table-scroll">
          <table>
            <thead>
              <tr>
                <th scope="col">终端宽度</th>
                <th scope="col">排版行为</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="row in widthRows" :key="row.range">
                <td class="mono">{{ row.range }}</td>
                <td><span class="muted">{{ row.behavior }}</span></td>
              </tr>
            </tbody>
          </table>
        </div>
      </article>

      <div class="callout output-tip">
        <span aria-hidden="true">›</span>
        <span>
          退出码：<code>0</code> 成功 / <code>1</code> 明确失败 / <code>2</code> 用户中止（CTRL-C）。
          脚本据此分支，不必解析自然语言输出。
        </span>
      </div>
    </div>
  </section>
</template>

<style scoped>
.output-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(360px, 1fr));
  gap: 16px;
  margin-bottom: 16px;
}

.block {
  display: grid;
  gap: 12px;
  align-content: start;
}

.block-wide {
  margin-bottom: 16px;
}

.block-title {
  margin: 0;
  font-size: 1rem;
}

.block-note {
  margin: 0;
  font-size: 0.86rem;
  color: var(--text-dim);
}

.block-note code {
  color: #a5f3ec;
}

.prefix {
  color: var(--cyan);
  font-weight: 600;
}

.output-tip {
  align-items: baseline;
}

.output-tip code {
  color: #a5f3ec;
}

@media (max-width: 760px) {
  .output-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
