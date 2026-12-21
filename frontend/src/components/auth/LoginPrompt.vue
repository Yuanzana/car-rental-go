<template>
  <el-dialog v-model="loginPrompt.visible" class="login-prompt" width="420px" align-center
             title="请先登录" destroy-on-close @closed="loginDismissed">
    <p class="prompt-tip">
      {{ loginPrompt.action ? `登录后即可${loginPrompt.action}。` : '登录后即可使用该功能。' }}
    </p>
    <LoginForm @success="onSuccess" />
  </el-dialog>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import {
  hostLoginPrompt,
  loginDismissed,
  loginPrompt,
  loginSucceeded,
  unhostLoginPrompt
} from '../../composables/useLoginPrompt'
import { roleHome } from '../../stores/auth'
import type { TokenPayload } from '../../types/models'
import LoginForm from './LoginForm.vue'

const route = useRoute()
const router = useRouter()

function onSuccess(data: TokenPayload) {
  ElMessage.success(`欢迎，${data.nickname || data.username}`)
  // 当前页面不属于这个角色（车商、管理员在租客页面登录）：去各自的工作台，不再继续刚才的操作
  const roles = route.meta.roles
  if (roles && !roles.includes(data.role)) {
    loginDismissed()
    router.push(roleHome(data.role))
    return
  }
  loginSucceeded()
}

// 卸载（例如跳到登录页、登录为车商后去控制台）时弹窗随组件销毁，状态要一起复位，
// 否则下次回到门户会直接弹出；守卫也靠这个标记判断当前页面能不能弹出提醒
onMounted(hostLoginPrompt)
onBeforeUnmount(unhostLoginPrompt)
</script>

<style scoped>
.prompt-tip {
  margin: 0 0 16px;
  color: var(--muted);
  font-size: 13px;
  line-height: 1.7;
}
</style>
