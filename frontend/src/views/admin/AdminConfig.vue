<template>
  <div>
    <div class="toolbar">
      <h3 class="page-title">系统配置</h3>
      <div class="filters">
        <el-button @click="load">刷新</el-button>
      </div>
    </div>

    <el-card shadow="never">
      <el-alert type="info" :closable="false" class="tip"
                title="普通配置保存在 sys_config 表；敏感配置由部署环境变量提供并已加密托管，只能查看状态，不能在此页面读取或修改。" />
      <el-table :data="rows" v-loading="loading" empty-text="暂无配置项">
        <el-table-column prop="configKey" label="配置键" width="180" />
        <el-table-column label="配置值" min-width="260">
          <template #default="{ row }">
            <el-input v-if="row.encrypted === 1" :model-value="'••••••••'" disabled
                      placeholder="由部署环境变量提供" />
            <el-input v-else v-model="row.editValue" placeholder="请输入配置值" />
          </template>
        </el-table-column>
        <el-table-column label="存储方式" width="100">
          <template #default="{ row }">
            <el-tag size="small" :type="row.encrypted === 1 ? 'warning' : 'info'">
              {{ row.encrypted === 1 ? '环境托管' : '普通配置' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="remark" label="说明" min-width="220" show-overflow-tooltip />
        <el-table-column label="操作" width="90">
          <template #default="{ row }">
            <el-button v-if="row.encrypted !== 1" size="small" type="primary"
                       :loading="savingKey === row.configKey"
                       @click="save(row)">保存</el-button>
            <el-tooltip v-else content="请在部署环境变量中修改" placement="top">
              <span class="readonly-hint">只读</span>
            </el-tooltip>
          </template>
        </el-table-column>
      </el-table>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { adminApi } from '../../api/modules/admin'
import type { AdminConfigItem } from '../../types/models'
import { errorMessage } from '../../utils/error'

const rows = ref<AdminConfigItem[]>([])
const loading = ref(false)
const savingKey = ref('')

async function load() {
  loading.value = true
  try {
    const data = await adminApi.configs()
    rows.value = (data || []).map((item) => ({
      ...item,
      editValue: item.encrypted === 1 ? '' : (item.configValue ?? '')
    }))
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    loading.value = false
  }
}

async function save(row: AdminConfigItem) {
  if (row.encrypted === 1) {
    ElMessage.warning('敏感配置仅由部署环境变量提供，不支持在管理后台修改')
    return
  }
  savingKey.value = row.configKey
  try {
    await adminApi.updateConfig(row.configKey, row.editValue ?? '')
    ElMessage.success(`已保存 ${row.configKey}`)
    load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    savingKey.value = ''
  }
}

onMounted(load)
</script>

<style scoped>
.filters {
  display: flex;
  gap: 8px;
}
.tip {
  margin-bottom: 12px;
}
.readonly-hint {
  color: #909399;
  font-size: 12px;
}
</style>
