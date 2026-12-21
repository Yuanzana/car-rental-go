<template>
  <div v-if="sources.length" class="source-list">
    <div class="source-heading">参考来源</div>
    <ol v-if="kbItems.length" class="source-items">
      <li v-for="item in kbItems" :key="`kb-${item.index}`" class="source-item kb">
        <span class="source-index">[{{ item.index }}]</span>
        <span class="source-name">{{ item.source.title }}</span>
        <span v-if="item.source.version" class="source-version">{{ item.source.version }}</span>
        <span v-if="item.source.sectionPath" class="source-section">· {{ item.source.sectionPath }}</span>
      </li>
    </ol>
    <template v-if="webItems.length">
      <div class="web-disclaimer">以下来自网络公开资料，仅供参考</div>
      <ol class="source-items">
        <li v-for="item in webItems" :key="`web-${item.index}`" class="source-item web">
          <span class="source-index">[{{ item.index }}]</span>
          <template v-if="isHttpUrl(item.source.url)">
            <a :href="item.source.url" class="source-link" rel="noopener noreferrer" target="_blank">{{ item.source.title }}</a>
          </template>
          <span v-else class="source-name">{{ item.source.title }}</span>
          <span v-if="item.source.site" class="source-site">· {{ item.source.site }}</span>
          <span v-if="item.source.snippet" class="source-snippet">{{ item.source.snippet }}</span>
        </li>
      </ol>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { Source } from '../../types/chat'
import { isHttpUrl } from '../../utils/url'

const props = defineProps<{ sources: Source[] }>()

interface IndexedSource {
  index: number
  source: Source
}

// 数组顺序即正文里 [1] [2] 的编号：保留原始序号，KB 与 WEB 分组展示
const indexed = computed<IndexedSource[]>(() => (props.sources || []).map((source, i) => ({ index: i + 1, source })))
const kbItems = computed(() => indexed.value.filter((x) => x.source.type === 'KB') as Array<{ index: number; source: Extract<Source, { type: 'KB' }> }>)
const webItems = computed(() => indexed.value.filter((x) => x.source.type === 'WEB') as Array<{ index: number; source: Extract<Source, { type: 'WEB' }> }>)
</script>

<style scoped>
.source-list {
  margin-top: 8px;
  padding: 9px 12px;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: #fff;
  font-size: 12px;
  color: var(--muted);
  line-height: 1.65;
}
.source-heading {
  margin-bottom: 4px;
  color: var(--muted-2);
  font-size: 11px;
  font-weight: 600;
}
.source-items {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.source-item {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 4px;
  word-break: break-word;
}
.source-index {
  flex: 0 0 auto;
  color: var(--brand-deep);
  font-weight: 600;
}
.source-name {
  color: var(--ink);
  font-weight: 500;
}
.source-version {
  color: var(--muted-2);
}
.source-section {
  color: var(--muted);
}
.source-link {
  color: var(--brand-deep);
  font-weight: 500;
  text-decoration: underline;
  text-underline-offset: 2px;
}
.source-site {
  color: var(--muted-2);
}
.source-snippet {
  flex-basis: 100%;
  color: var(--muted);
  font-size: 11px;
}
.web-disclaimer {
  margin: 7px 0 3px;
  padding-top: 6px;
  border-top: 1px dashed var(--line);
  color: #b45309;
  font-size: 11px;
}
</style>
