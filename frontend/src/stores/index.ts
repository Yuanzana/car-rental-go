import { createPinia } from 'pinia'

/** 供 api/client、router 等非组件模块在 setup 外使用 Pinia store */
export const pinia = createPinia()
