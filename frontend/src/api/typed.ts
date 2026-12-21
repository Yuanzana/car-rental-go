import type { paths, components } from './schema'

export type Schemas = components['schemas']

/**
 * 某接口成功响应（HTTP 200 JSON）里的 data 类型；失败响应不包在 data 里，这里不取。
 * 对 OpenAPI 里 data 写得比较宽松的接口（如 admin/merchant/kb 的分页对象），由调用方在 types/ 里补精确类型。
 */
export type ApiData<
  Path extends keyof paths,
  Method extends keyof paths[Path]
> = paths[Path][Method] extends {
  responses: {
    200: {
      content: {
        'application/json': infer R
      }
    }
  }
}
  ? R extends { data?: infer D }
    ? D
    : never
  : never

export type HttpResponseData<R> = R extends { data?: infer D } ? D : never
