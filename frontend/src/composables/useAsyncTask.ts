import { computed, ref, shallowRef } from 'vue'

export interface AsyncTask<T> {
  loading: ReturnType<typeof ref<boolean>>
  error: ReturnType<typeof ref<string>>
  data: ReturnType<typeof shallowRef<T | null>>
  run: (...args: any[]) => Promise<T | undefined>
  reset: () => void
}

/** loading / error / 重试的通用封装；并发调用只接受最后一次结果 */
export function useAsyncTask<T>(task: (...args: any[]) => Promise<T>): AsyncTask<T> {
  const loading = ref(false)
  const error = ref('')
  const data = shallowRef<T | null>(null)
  let seq = 0

  async function run(...args: any[]): Promise<T | undefined> {
    const id = ++seq
    loading.value = true
    error.value = ''
    try {
      const result = await task(...args)
      if (id === seq) data.value = result
      return result
    } catch (e) {
      if (id === seq) error.value = e instanceof Error ? e.message : String(e || '请求失败')
      return undefined
    } finally {
      if (id === seq) loading.value = false
    }
  }

  function reset() {
    seq += 1
    loading.value = false
    error.value = ''
    data.value = null
  }

  return { loading, error, data, run, reset } as AsyncTask<T>
}

/** 供组件按需派生：是否有过错误 */
export function useAsyncTaskError(task: AsyncTask<unknown>) {
  return computed(() => !!task.error.value)
}
