import type { RouteRecordRaw } from 'vue-router'
import type { Role } from '../types/enums'
import PortalLayout from '../layouts/PortalLayout.vue'
import ConsoleLayout from '../layouts/ConsoleLayout.vue'

declare module 'vue-router' {
  interface RouteMeta {
    public?: boolean
    roles?: Role[]
    login?: string
    title?: string
  }
}

export const routes: RouteRecordRaw[] = [
  { path: '/login', component: () => import('../views/Login.vue'), meta: { public: true } },
  {
    path: '/session-unavailable',
    component: () => import('../views/SessionUnavailable.vue'),
    meta: { title: '登录状态待确认', public: true }
  },
  {
    path: '/',
    component: PortalLayout,
    meta: { roles: ['CUSTOMER'] },
    children: [
      // 不登录也能浏览：首页、租车、车辆详情
      { path: '', component: () => import('../views/portal/Home.vue'), meta: { title: '首页', public: true } },
      { path: 'cars', component: () => import('../views/portal/cars/Cars.vue'), meta: { title: '租车', public: true } },
      {
        path: 'cars/:id',
        component: () => import('../views/portal/car/CarDetail.vue'),
        meta: { title: '车辆详情', public: true }
      },
      // 其余页面需要登录；login 是游客点进来时登录提醒里的说明
      {
        path: 'orders',
        component: () => import('../views/portal/orders/Orders.vue'),
        meta: { title: '我的订单', login: '查看我的订单' }
      },
      {
        path: 'orders/:orderNo/return',
        component: () => import('../views/portal/orders/ReturnInspection.vue'),
        meta: { title: '自助还车', login: '提交还车检查' }
      },
      {
        path: 'benefits',
        component: () => import('../views/portal/Benefits.vue'),
        meta: { title: '会员中心', login: '查看会员权益' }
      },
      {
        path: 'appointments',
        component: () => import('../views/portal/Appointments.vue'),
        meta: { title: '我的预约', login: '查看我的预约' }
      },
      {
        path: 'favorites',
        component: () => import('../views/portal/Favorites.vue'),
        meta: { title: '我的收藏', login: '查看我的收藏' }
      },
      {
        path: 'wallet',
        component: () => import('../views/portal/Wallet.vue'),
        meta: { title: '我的钱包', login: '使用钱包' }
      },
      {
        path: 'merchant-apply',
        component: () => import('../views/portal/MerchantApply.vue'),
        meta: { title: '车商入驻', login: '申请车商入驻' }
      },
      {
        path: 'chat',
        component: () => import('../views/portal/chat/Chat.vue'),
        meta: { title: 'AI 助手', login: '使用 AI 助手' }
      }
    ]
  },
  {
    path: '/merchant',
    component: ConsoleLayout,
    meta: { roles: ['MERCHANT'] },
    children: [
      { path: '', component: () => import('../views/merchant/MerchantDashboard.vue'), meta: { title: '工作台' } },
      {
        path: 'cars',
        component: () => import('../views/merchant/cars/MerchantCars.vue'),
        meta: { title: '车辆管理' }
      },
      { path: 'orders', component: () => import('../views/merchant/MerchantOrders.vue'), meta: { title: '订单核销' } },
      {
        path: 'inspections',
        component: () => import('../views/merchant/InspectionReview.vue'),
        meta: { title: '还车审核' }
      },
      {
        path: 'appointments',
        component: () => import('../views/merchant/MerchantAppointments.vue'),
        meta: { title: '预约处理' }
      }
    ]
  },
  {
    path: '/admin',
    component: ConsoleLayout,
    meta: { roles: ['ADMIN'] },
    children: [
      { path: '', component: () => import('../views/admin/AdminDashboard.vue'), meta: { title: '数据看板' } },
      { path: 'audits', component: () => import('../views/admin/AdminAudits.vue'), meta: { title: '审核中心' } },
      { path: 'users', component: () => import('../views/admin/AdminUsers.vue'), meta: { title: '用户管理' } },
      { path: 'orders', component: () => import('../views/admin/AdminOrders.vue'), meta: { title: '订单监管' } },
      {
        path: 'inspections',
        component: () => import('../views/admin/InspectionReview.vue'),
        meta: { title: '还车审核' }
      },
      { path: 'fee-rules', component: () => import('../views/admin/FeeRules.vue'), meta: { title: '费用规则' } },
      { path: 'kb', component: () => import('../views/admin/kb/AdminKb.vue'), meta: { title: '知识库' } },
      { path: 'stores', component: () => import('../views/admin/AdminStores.vue'), meta: { title: '网点管理' } },
      { path: 'config', component: () => import('../views/admin/AdminConfig.vue'), meta: { title: '系统配置' } }
    ]
  },
  { path: '/:pathMatch(.*)*', redirect: '/' }
]
