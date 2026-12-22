<template>
  <div class="login-form">
    <el-tabs v-model="tab" class="login-tabs">
      <el-tab-pane label="登录" name="login">
        <el-form :model="form" label-position="top" @submit.prevent="doLogin">
          <el-form-item label="用户名">
            <el-input v-model="form.username" size="large" placeholder="请输入用户名" />
          </el-form-item>
          <el-form-item label="密码">
            <el-input v-model="form.password" type="password" show-password size="large"
                      placeholder="请输入密码" @keyup.enter="doLogin" />
          </el-form-item>
          <el-button type="primary" size="large" style="width: 100%" :loading="loading" @click="doLogin">
            登录
          </el-button>
        </el-form>
      </el-tab-pane>

      <el-tab-pane label="注册" name="register">
        <el-form :model="reg" label-position="top" @submit.prevent="doRegister" @keyup.enter="doRegister">
          <el-form-item label="用户名（4-20 位）">
            <el-input v-model="reg.username" size="large" placeholder="设置登录用户名" />
          </el-form-item>
          <el-form-item label="密码（8-32 位，含字母和数字）">
            <el-input v-model="reg.password" type="password" show-password size="large"
                      placeholder="设置密码（至少 8 位，含字母和数字）" />
          </el-form-item>
          <el-form-item label="昵称">
            <el-input v-model="reg.nickname" size="large" placeholder="选填" />
          </el-form-item>
          <el-button type="primary" size="large" style="width: 100%" :loading="loading" @click="doRegister">
            注册并登录
          </el-button>
        </el-form>
      </el-tab-pane>
    </el-tabs>

    <div v-if="demoAccounts.length" class="demo-accounts">
      <div class="demo-head">
        <b>本地演示账号</b>
        <span>点击自动填充账号和密码</span>
      </div>
      <button v-for="account in demoAccounts" :key="account.username" type="button"
              :class="['demo-item', { active: isDemoFilled(account) }]"
              @click="fillDemo(account)">
        <span class="demo-role">{{ account.label }}</span>
        <span class="demo-cred">
          <span class="demo-user">{{ account.username }}</span>
          <span class="demo-divider">/</span>
          <code class="demo-pass">{{ account.password }}</code>
        </span>
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { authApi } from '../../api/modules/auth'
import { useAuthStore } from '../../stores/auth'
import type { LoginReq, RegisterReq, TokenPayload } from '../../types/models'
import { errorMessage } from '../../utils/error'

// 登录页和登录提醒弹窗共用；成功后由调用方决定去哪里、继续做什么（mode 区分登录 / 注册）
const emit = defineEmits<{ (e: 'success', data: TokenPayload, mode: 'login' | 'register'): void }>()

const auth = useAuthStore()
const tab = ref('login')
const loading = ref(false)
const form = reactive<LoginReq>({ username: '', password: '' })
const reg = reactive<RegisterReq>({ username: '', password: '', nickname: '' })

interface DemoAccount {
  label: string
  username: string
  password: string
}

// 本地演示只在构建时显式开启 DEMO_ACCOUNTS_ENABLED=true 且提供口令时展示；
// 口令由 docker compose 构建参数注入，不写进仓库源码或生产构建。
const demoEnabled = String(import.meta.env.VITE_DEMO_ACCOUNTS_ENABLED || '').toLowerCase() === 'true'
const demoPassword = import.meta.env.VITE_DEMO_PASSWORD || ''
const demoAccounts: DemoAccount[] = demoEnabled && demoPassword
  ? [
      { label: '平台管理员', username: 'admin', password: demoPassword },
      { label: '车商', username: 'merchant', password: demoPassword },
      { label: '租客', username: 'user', password: demoPassword }
    ]
  : []

function isDemoFilled(account: DemoAccount) {
  return form.username === account.username && form.password === account.password
}

function fillDemo(account: DemoAccount) {
  tab.value = 'login'
  form.username = account.username
  form.password = account.password
}

async function submit(payload: LoginReq | RegisterReq, mode: 'login' | 'register') {
  if (loading.value) return
  loading.value = true
  try {
    const data = mode === 'register'
      ? await authApi.register(payload as RegisterReq)
      : await authApi.login(payload as LoginReq)
    auth.saveLogin(data)
    emit('success', data, mode)
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    loading.value = false
  }
}

const doLogin = () => {
  if (!String(form.username || '').trim() || !form.password) {
    ElMessage.warning('请输入用户名和密码')
    return
  }
  submit({ ...form }, 'login')
}
const doRegister = () => {
  if (loading.value) return
  const username = String(reg.username || '').trim()
  if (username.length < 4 || username.length > 20) {
    ElMessage.warning('用户名长度需为 4-20 位')
    return
  }
  if (!/^(?=.*[A-Za-z])(?=.*\d).{8,32}$/.test(reg.password)) {
    ElMessage.warning('密码需为 8-32 位，且同时包含字母和数字')
    return
  }
  submit({ ...reg, username }, 'register')
}
</script>

<style scoped>
.login-tabs :deep(.el-tabs__header) {
  margin-bottom: 20px;
}
.login-tabs :deep(.el-tabs__item) {
  font-size: 15px;
  height: 42px;
}
.demo-accounts {
  margin-top: 24px;
  padding: 12px 14px;
  border-radius: 8px;
  background: var(--bg-soft);
  border: 1px solid var(--line);
}
.demo-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 4px;
  color: var(--muted);
  font-size: 12px;
}
.demo-head b {
  color: var(--ink);
  font-size: 13px;
  font-weight: 500;
}
.demo-item {
  width: 100%;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 3px;
  margin-top: 8px;
  padding: 8px 10px;
  border: 1px solid var(--line);
  border-radius: 6px;
  background: #fff;
  color: var(--ink);
  text-align: left;
  cursor: pointer;
  transition: border-color 0.2s, background 0.2s;
}
.demo-item:hover,
.demo-item.active {
  border-color: var(--brand);
  background: #fffdf5;
}
.demo-role {
  color: var(--muted);
  font-size: 12px;
  line-height: 1.4;
}
.demo-cred {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  line-height: 1.4;
}
.demo-user {
  font-weight: 600;
}
.demo-divider {
  color: var(--muted);
}
.demo-pass {
  color: var(--muted);
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 11px;
  word-break: break-all;
}
</style>
