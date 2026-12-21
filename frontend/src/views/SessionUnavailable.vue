<template>
  <div class="session-page">
    <div class="session-card">
      <div class="session-mark">!</div>
      <h1>登录状态待确认</h1>
      <p>暂时无法连接服务校验你的登录状态，已为你保留当前登录凭证。</p>
      <p class="session-reason">{{ message }}</p>
      <p v-if="redirect" class="session-target">原目标：{{ redirect }}</p>
      <div class="session-actions">
        <el-button type="primary" :loading="trying" @click="retry">重新检查</el-button>
        <el-button @click="relogin">退出并重新登录</el-button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '../stores/auth'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const trying = ref(false)
const redirect = computed(() => (typeof route.query.redirect === 'string' ? route.query.redirect : ''))
const message = computed(() => (typeof route.query.message === 'string' ? route.query.message : '服务暂时不可用，请稍后重试'))

async function retry() {
  if (trying.value) return
  trying.value = true
  try {
    await router.replace(redirect.value || '/')
  } catch {
    /* 守卫会自行跳转，失败时留在本页 */
  } finally {
    trying.value = false
  }
}

function relogin() {
  const target = redirect.value
  auth.clearLogin()
  router.replace({ path: '/login', query: target ? { redirect: target } : {} })
}
</script>

<style scoped>
.session-page {
  min-height: 100vh;
  display: grid;
  place-items: center;
  padding: 24px;
  background: var(--bg-soft, #f5f6f8);
}
.session-card {
  width: min(480px, 100%);
  padding: 36px 34px;
  border: 1px solid var(--line, #e5e7eb);
  border-radius: 14px;
  background: #fff;
  text-align: center;
  box-shadow: 0 18px 45px rgba(15, 23, 42, 0.08);
}
.session-mark {
  width: 46px;
  height: 46px;
  margin: 0 auto 16px;
  border-radius: 50%;
  display: grid;
  place-items: center;
  background: #fff4d6;
  color: #a16207;
  font-size: 24px;
  font-weight: 700;
}
h1 { margin: 0 0 12px; font-size: 24px; color: var(--ink, #111827); }
p { margin: 8px 0; color: var(--muted, #6b7280); line-height: 1.7; font-size: 14px; }
.session-reason { color: #b45309; }
.session-target { word-break: break-all; font-size: 12px; color: var(--muted-2, #9ca3af); }
.session-actions { display: flex; gap: 12px; justify-content: center; margin-top: 24px; }
</style>
