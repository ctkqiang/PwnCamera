<script setup lang="ts">
import CodeBlock from './CodeBlock.vue'
import SectionHeading from './SectionHeading.vue'
import { webEndpoints, webNotes, webQuickStart } from '../data/content'
</script>

<template>
  <section id="web" class="section">
    <div class="wrap">
      <SectionHeading
        index="05 / Web 看板"
        title="浏览器实时看板：一条命令，五个公开摄像头源"
        desc="pwncamera web 用 Gin 起一个本地 HTTP 服务（默认 127.0.0.1:8080），把 feeds 的公开交通 / 气象摄像头渲染成自动刷新的页面：每 5 秒重拉清单、重载快照，支持过滤、暂停与逐源报错。"
      />

      <div class="url-card">
        <span class="url-label">本地地址</span>
        <code class="url-value">http://127.0.0.1:8080</code>
        <span class="url-note">默认只监听本机；换端口用 <code>--addr</code></span>
      </div>

      <div class="quick">
        <CodeBlock :code="webQuickStart" label="shell" />
      </div>

      <div class="endpoints">
        <header class="endpoints-head">
          <h3 class="endpoints-title">HTTP 端点</h3>
          <p class="endpoints-note">
            前端只调用这些接口；页面本身不引外部脚本、字体或 CDN。
          </p>
        </header>

        <div class="table-scroll">
          <table>
            <thead>
              <tr>
                <th scope="col">方法</th>
                <th scope="col">路径</th>
                <th scope="col">说明</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="row in webEndpoints" :key="row.path">
                <td class="mono">{{ row.method }}</td>
                <td class="mono">{{ row.path }}</td>
                <td><span class="muted">{{ row.desc }}</span></td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <div class="notes">
        <article v-for="note in webNotes" :key="note.title" class="note">
          <h3 class="note-title">{{ note.title }}</h3>
          <p class="note-body">{{ note.body }}</p>
        </article>
      </div>

      <div class="callout web-tip">
        <span aria-hidden="true">!</span>
        <span>
          看板<strong>没有鉴权</strong>：默认只监听 <code>127.0.0.1</code>，改成
          <code>0.0.0.0</code> 会暴露给同一局域网里的任何人，启动时会打印告警。
          只读公开数据源、不扫描私网；快照只按「数据源 + 摄像头 ID」从注册表取，
          不接受任意 URL。仅限已授权用途。
        </span>
      </div>
    </div>
  </section>
</template>

<style scoped>
.url-card {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px 14px;
  padding: 12px 16px;
  border: 1px solid rgba(88, 166, 255, 0.35);
  border-radius: 10px;
  background: rgba(88, 166, 255, 0.06);
  margin-bottom: 18px;
}

.url-label {
  font-size: 0.75rem;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: var(--text-faint);
}

.url-value {
  font-family: var(--mono);
  font-size: 0.95rem;
  color: #79c0ff;
}

.url-note {
  font-size: 0.82rem;
  color: var(--text-faint);
}

.url-note code {
  color: #a5f3ec;
}

.quick {
  margin-bottom: 26px;
}

.endpoints-head {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 8px 14px;
  margin-bottom: 10px;
}

.endpoints-title {
  margin: 0;
  font-family: var(--mono);
  font-size: 0.95rem;
  color: var(--cyan);
}

.endpoints-note {
  margin: 0;
  font-size: 0.82rem;
  color: var(--text-faint);
}

.endpoints {
  margin-bottom: 24px;
}

.notes {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
  gap: 14px;
  margin-bottom: 20px;
}

.note {
  border: 1px solid var(--border);
  border-radius: 10px;
  padding: 14px 16px;
  background: rgba(255, 255, 255, 0.015);
}

.note-title {
  margin: 0 0 6px;
  font-size: 0.92rem;
  color: var(--text);
}

.note-body {
  margin: 0;
  font-size: 0.84rem;
  line-height: 1.65;
  color: var(--text-faint);
}

.web-tip {
  align-items: baseline;
}
</style>
