<script setup lang="ts">
import SectionHeading from './SectionHeading.vue'
import { commandGroups } from '../data/content'
</script>

<template>
  <section id="commands" class="section">
    <div class="wrap">
      <SectionHeading
        index="03 / 命令"
        title="命令参考"
        desc="所有命令都以 pwncamera 开头。表格里的 <angle> 是占位符，实际使用时替换成值。"
      />

      <div class="groups">
        <article v-for="group in commandGroups" :key="group.id" class="group">
          <header class="group-head">
            <h3 class="group-title">{{ group.title }}</h3>
            <p class="group-note">{{ group.note }}</p>
          </header>

          <div class="table-scroll">
            <table>
              <thead>
                <tr>
                  <th scope="col">命令 / 开关</th>
                  <th scope="col">说明</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="row in group.rows" :key="row.command">
                  <td class="mono">{{ row.command }}</td>
                  <td><span class="muted">{{ row.desc }}</span></td>
                </tr>
              </tbody>
            </table>
          </div>
        </article>
      </div>

      <div class="callout commands-tip">
        <span aria-hidden="true">›</span>
        <span>
          字典文件：<code>-ou</code> / <code>-u</code> / <code>-p</code> 的值既可以是字面量，也可以是文件路径，
          文件会逐行读取。空字符串表示匿名访问，直接省略则不尝试空口令。
        </span>
      </div>
    </div>
  </section>
</template>

<style scoped>
.groups {
  display: grid;
  gap: 26px;
}

.group-head {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 8px 14px;
  margin-bottom: 10px;
}

.group-title {
  margin: 0;
  font-family: var(--mono);
  font-size: 0.95rem;
  color: var(--cyan);
  letter-spacing: 0.01em;
}

.group-note {
  margin: 0;
  font-size: 0.82rem;
  color: var(--text-faint);
}

.commands-tip {
  margin-top: 22px;
  align-items: baseline;
}

.commands-tip code {
  color: #a5f3ec;
}
</style>
