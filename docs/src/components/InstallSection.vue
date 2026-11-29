<script setup lang="ts">
import { ref } from 'vue'

import CodeBlock from './CodeBlock.vue'
import SectionHeading from './SectionHeading.vue'
import { installMethods } from '../data/content'

const activeId = ref<string>(installMethods[0]?.id ?? 'go')

function select(id: string): void {
  activeId.value = id
}
</script>

<template>
  <section id="install" class="section">
    <div class="wrap">
      <SectionHeading
        index="01 / 安装"
        title="选一种方式装好它"
        desc="单文件二进制，不需要 Python、不需要 root。装好后 pwncamera version 应能打印版本与平台。"
      />

      <div class="tabs" role="tablist" aria-label="安装方式">
        <button
          v-for="method in installMethods"
          :key="method.id"
          type="button"
          role="tab"
          class="tab"
          :class="{ active: activeId === method.id }"
          :aria-selected="activeId === method.id"
          :aria-controls="`panel-${method.id}`"
          @click="select(method.id)"
        >
          {{ method.label }}
        </button>
      </div>

      <div
        v-for="method in installMethods"
        v-show="activeId === method.id"
        :id="`panel-${method.id}`"
        :key="method.id"
        role="tabpanel"
        class="panel"
      >
        <p class="panel-note">{{ method.note }}</p>

        <CodeBlock :code="method.code" :label="method.id === 'release' ? 'bash' : 'shell'" />

        <p class="panel-hint">
          <span class="hint-key">说明</span>
          {{ method.hint }}
        </p>
      </div>

      <div class="callout callout-info install-tip">
        <span aria-hidden="true">›</span>
        <span>
          Windows 用户请把解压出的可执行文件所在目录加入 PATH；Termux 下
          <code>go install</code> 会把二进制放到 <code>$GOPATH/bin</code>，可直接
          <code>echo $PATH</code> 确认。
        </span>
      </div>
    </div>
  </section>
</template>

<style scoped>
.tabs {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 18px;
}

.tab {
  font-family: var(--mono);
  font-size: 0.82rem;
  color: var(--text-dim);
  background: rgba(255, 255, 255, 0.02);
  border: 1px solid var(--border);
  border-radius: 9px;
  padding: 8px 14px;
  cursor: pointer;
  transition: color 0.15s ease, border-color 0.15s ease, background 0.15s ease;
}

.tab:hover {
  color: var(--text);
  border-color: #2a3849;
}

.tab.active {
  color: #062622;
  background: linear-gradient(135deg, #2ee6d6, #22b8ad);
  border-color: transparent;
  font-weight: 600;
}

.panel {
  display: grid;
  gap: 12px;
}

.panel-note {
  margin: 0;
  color: var(--text-dim);
  font-size: 0.93rem;
  max-width: 74ch;
}

.panel-hint {
  display: flex;
  gap: 8px;
  align-items: baseline;
  margin: 0;
  font-size: 0.83rem;
  color: var(--text-faint);
}

.hint-key {
  font-family: var(--mono);
  font-size: 0.7rem;
  letter-spacing: 0.1em;
  color: var(--cyan);
  border: 1px solid rgba(46, 230, 214, 0.3);
  border-radius: 5px;
  padding: 1px 6px;
  white-space: nowrap;
}

.install-tip {
  margin-top: 18px;
  align-items: baseline;
}

.install-tip code {
  color: #a5f3ec;
}
</style>
