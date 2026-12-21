<template>
  <div class="login-page">
    <div class="login-visual" :style="{ backgroundImage: `url(${LOGIN_IMAGE})` }">
      <div class="visual-shade"></div>
      <router-link to="/" class="visual-brand">
        <span class="brand-mark">星</span>
        <span>星辰租车</span>
      </router-link>
      <div class="visual-copy fade-up">
        <div class="eyebrow">自由出发 · 自在星辰</div>
        <h1>好车随行<br />说走就走</h1>
        <p>100+ 车型 · 信用免押 · 异地还车 · 7×24 小时道路救援</p>
        <div class="visual-points">
          <span>全国多城送车</span>
          <span>免费取消</span>
          <span>不限里程</span>
        </div>
      </div>
      <div class="visual-foot">© 2026 星辰租车 · AI 智能汽车租赁系统</div>
    </div>

    <div class="login-panel">
      <div class="login-box fade-up delay-1">
        <div class="login-head">
          <h2>欢迎回来</h2>
          <p>登录后即可找车、下单、管理订单与咨询 AI 助手</p>
        </div>

        <el-alert v-if="expired" class="login-expired" type="info" :closable="false" show-icon
                  title="登录状态已失效，请重新登录"
                  description="账号被禁用、密码被重置或角色变更（例如车商资质审核通过）都会让之前的登录立即失效。" />

        <LoginForm @success="afterLogin" />

        <router-link to="/" class="back-home">← 返回首页</router-link>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import LoginForm from '../components/auth/LoginForm.vue'
import { roleHome } from '../stores/auth'
import type { TokenPayload } from '../types/models'
import type { Role } from '../types/enums'
import { LOGIN_IMAGE } from '../utils/images'

const router = useRouter()
const route = useRoute()
// 因登录态失效被跳转过来时（见 api/client redirectToLogin）说明原因
const expired = ref(route.query.expired === '1')

function afterLogin(data: TokenPayload, mode: 'login' | 'register') {
  ElMessage.success(mode === 'register' ? '注册成功' : `欢迎，${data.nickname || data.username}`)
  // 直接输入地址访问需要登录的页面时，路由守卫会带上 redirect（见 router）；登录后回到那里
  router.push(backTo(route.query.redirect, data.role))
}

/** 登录后去哪：redirect（见上）只接受站内路径，避免登录链接被用来跳到外部站点 */
function backTo(redirect: unknown, role: Role) {
  if (typeof redirect === 'string' && /^\/(?![/\\])/.test(redirect) && !redirect.startsWith('/login')) {
    return redirect
  }
  return roleHome(role)
}
</script>

<style scoped>
.login-page {
  min-height: 100vh;
  display: grid;
  grid-template-columns: 1.15fr 1fr;
  background: #fff;
}
.login-visual {
  position: relative;
  background-size: cover;
  background-position: center;
  color: #fff;
  padding: 36px 46px;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.visual-shade {
  position: absolute;
  inset: 0;
  background: linear-gradient(180deg, rgba(18, 28, 39, 0.7) 0%, rgba(18, 28, 39, 0.28) 45%, rgba(18, 28, 39, 0.78) 100%);
}
.visual-brand {
  position: relative;
  z-index: 1;
  display: inline-flex;
  align-items: center;
  gap: 10px;
  color: #fff;
  font-size: 18px;
  font-weight: 600;
  letter-spacing: 1px;
  width: fit-content;
}
.brand-mark {
  width: 32px;
  height: 32px;
  border-radius: 7px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: var(--brand);
  color: var(--ink);
  font-size: 17px;
  font-weight: 700;
}
.visual-copy {
  position: relative;
  z-index: 1;
  margin-top: auto;
  margin-bottom: auto;
  max-width: 520px;
}
.eyebrow {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  color: var(--brand-strong);
  font-size: 12px;
  font-weight: 600;
  letter-spacing: 3px;
}
.eyebrow::before {
  content: '';
  width: 24px;
  height: 2px;
  background: var(--brand-strong);
}
.visual-copy h1 {
  margin-top: 18px;
  font-size: 52px;
  font-weight: 500;
  line-height: 1.18;
  letter-spacing: 3px;
}
.visual-copy p {
  margin-top: 18px;
  color: rgba(255, 255, 255, 0.78);
  font-size: 14px;
  letter-spacing: 0.5px;
}
.visual-points {
  display: flex;
  gap: 10px;
  flex-wrap: wrap;
  margin-top: 24px;
}
.visual-points span {
  padding: 6px 12px;
  border: 1px solid rgba(255, 255, 255, 0.24);
  border-radius: 100px;
  color: rgba(255, 255, 255, 0.86);
  font-size: 12px;
}
.visual-foot {
  position: relative;
  z-index: 1;
  color: rgba(255, 255, 255, 0.45);
  font-size: 11px;
}
.login-panel {
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 32px;
  background: #fff;
}
.login-box {
  width: 100%;
  max-width: 400px;
}
.login-head h2 {
  font-size: 30px;
  font-weight: 500;
  letter-spacing: 1px;
}
.login-head p {
  margin-top: 8px;
  color: var(--muted);
  font-size: 13px;
}
.login-expired {
  margin-top: 18px;
}
.login-form {
  margin-top: 22px;
}
.back-home {
  display: inline-block;
  margin-top: 22px;
  color: var(--muted);
  font-size: 13px;
}
.back-home:hover {
  color: var(--ink);
}

@media (max-width: 992px) {
  .login-page {
    grid-template-columns: 1fr;
  }
  .login-visual {
    display: none;
  }
  .login-panel {
    min-height: 100vh;
    padding: 28px 20px;
  }
}

@media (max-width: 480px) {
  .login-head h2 {
    font-size: 26px;
  }
}
</style>
