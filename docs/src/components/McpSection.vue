<script setup lang="ts">
import CodeBlock from './CodeBlock.vue'
import SectionHeading from './SectionHeading.vue'
import { mcpProtocolExample, mcpSteps, mcpTools } from '../data/content'
</script>

<template>
  <section id="mcp" class="section">
    <div class="wrap">
      <SectionHeading
        index="04 / MCP"
        title="MCP 接入：把 19 个工具、资源与工作流交给 LLM"
        desc="pwncamera 以 MCP（Model Context Protocol）stdio 服务端运行：提供 19 个带 ToolAnnotations 的工具、只读 Resources 与预设 Prompts，Claude Desktop / Cursor / 自建 agent 开箱即用。"
      />

      <ol class="steps">
        <li v-for="(step, index) in mcpSteps" :key="step.title" class="step">
          <div class="step-head">
            <span class="step-index">{{ String(index + 1).padStart(2, '0') }}</span>
            <h3 class="step-title">{{ step.title }}</h3>
          </div>

          <p class="step-body">{{ step.body }}</p>

          <div :class="['step-code', { 'prompt-code': step.label === 'prompt' }]">
            <CodeBlock :code="step.code" :label="step.label" />
          </div>
        </li>
      </ol>

      <div class="tools">
        <header class="tools-head">
          <h3 class="tools-title">19 个工具</h3>
          <p class="tools-note">
            参数名与 <code>pwncamera man mcp</code> 一致，<code>*</code> 为必填；全部含中英双语描述与 MCP <code>annotations</code>。
          </p>
        </header>

        <div class="table-scroll table-wide">
          <table>
            <thead>
              <tr>
                <th scope="col">工具</th>
                <th scope="col">作用</th>
                <th scope="col">关键参数</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="row in mcpTools" :key="row.tool">
                <td class="mono">{{ row.tool }}</td>
                <td><span class="muted">{{ row.desc }}</span></td>
                <td class="mono args">{{ row.args }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <div class="probe">
        <h3 class="probe-title">不接客户端也能验证协议</h3>
        <p class="probe-desc">
          stdio 就是一行一个 JSON-RPC：把请求写进管道，stdin 关闭后服务端自行退出。
          <code>tools/call</code> 的结果在 <code>content[].text</code>；缺参或危险动作没带
          <code>confirm=true</code> 时返回 <code>isError=true</code>，未知工具返回 JSON-RPC
          错误并附可用工具列表。
        </p>
        <CodeBlock :code="mcpProtocolExample" label="shell" />
      </div>

      <div class="callout mcp-tip">
        <span aria-hidden="true">!</span>
        <span>
          仅限<strong>已获书面授权</strong>的目标。危险动作（<code>onvif_control</code> 的
          reboot / reset / deface / undeface、<code>cache_manage clear</code>）必须显式
          <code>confirm=true</code>；抓拍与录像需要本机安装 <code>ffmpeg</code>。
        </span>
      </div>
    </div>
  </section>
</template>

<style scoped>
.steps {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(280px, 1fr));
  gap: 16px;
  margin: 0;
  padding: 0;
  list-style: none;
}

.step {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  min-width: 0;
  gap: 12px;
  align-content: start;
  padding: clamp(16px, 2.4vw, 22px);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: linear-gradient(180deg, var(--panel), var(--bg-soft));
}

.step-head {
  display: flex;
  align-items: baseline;
  gap: 12px;
}

.step-index {
  font-family: var(--mono);
  font-size: 0.82rem;
  color: var(--cyan);
  border: 1px solid rgba(46, 230, 214, 0.25);
  border-radius: 6px;
  padding: 1px 7px;
}

.step-title {
  margin: 0;
  font-size: 1.02rem;
}

.step-body {
  margin: 0;
  font-size: 0.885rem;
  color: var(--text-dim);
  max-width: 80ch;
}

/* 对话示例是给模型看的提示词，不是可复制命令：允许折行，避免在窄卡片里被裁掉。 */
.prompt-code :deep(.code-body) {
  white-space: normal;
}

.prompt-code :deep(.code-body code) {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.tools {
  margin-top: 30px;
}

.tools-head {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 8px 14px;
  margin-bottom: 10px;
}

.tools-title {
  margin: 0;
  font-family: var(--mono);
  font-size: 0.95rem;
  color: var(--cyan);
}

.tools-note {
  margin: 0;
  font-size: 0.82rem;
  color: var(--text-faint);
}

.tools-note code {
  color: #a5f3ec;
}

td.args {
  font-size: 0.78rem;
  color: var(--text-dim);
  white-space: normal;
}

.probe {
  margin-top: 30px;
  display: grid;
  gap: 12px;
}

.probe-title {
  margin: 0;
  font-size: 1rem;
}

.probe-desc {
  margin: 0;
  font-size: 0.885rem;
  color: var(--text-dim);
  max-width: 92ch;
}

.probe-desc code {
  color: #a5f3ec;
}

.mcp-tip {
  margin-top: 26px;
  align-items: baseline;
}

.mcp-tip code {
  color: #fde68a;
}
</style>
