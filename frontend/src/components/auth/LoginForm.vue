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

    <div class="login-hint">演示账号由管理员在部署环境中配置，请向管理员获取登录信息。</div>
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
.login-hint {
  margin-top: 24px;
  padding: 12px 14px;
  border-radius: 8px;
  background: var(--bg-soft);
  border: 1px solid var(--line);
  color: var(--muted);
  font-size: 12px;
  line-height: 1.7;
}
</style>
