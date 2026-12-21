// 从后端 OpenAPI 契约生成 src/api/schema.d.ts。
//
// backend/api/openapi.yaml 目前有几处 YAML 书写问题（行内 mapping 的 description 含逗号导致多出
// 值为 null 的伪属性；三个 admin dashboard 接口的 data 为空）。这里只在生成器内存中做最小修正，
// 不改动后端文件；契约修复后仍可直接用 `npx openapi-typescript <input> -o <output>`。
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import yaml from 'js-yaml'
import openapiTS, { astToString } from 'openapi-typescript'

const here = path.dirname(fileURLToPath(import.meta.url))
const root = path.resolve(here, '..')
const input = process.argv[2]
  ? path.resolve(process.cwd(), process.argv[2])
  : path.resolve(root, '../backend/api/openapi.yaml')
const output = process.argv[3]
  ? path.resolve(process.cwd(), process.argv[3])
  : path.resolve(root, 'src/api/schema.d.ts')

function sanitize(node, parentKey) {
  if (!node || typeof node !== 'object') return node
  if (Array.isArray(node)) {
    for (let i = 0; i < node.length; i += 1) node[i] = sanitize(node[i], parentKey)
    return node
  }
  for (const key of Object.keys(node)) {
    const value = node[key]
    if (parentKey === 'properties' && key === 'data' && (value === null || (Array.isArray(value) && value.length === 0))) {
      // 响应 schema 的 data 空缺或写成 [] 占位时按“任意数据”处理（{}）
      node[key] = {}
    } else if (value === null) {
      // 其余 null 属性是 YAML 行内 mapping 解析出的伪键
      delete node[key]
    } else {
      node[key] = sanitize(value, key)
    }
  }
  return node
}

const doc = sanitize(yaml.load(fs.readFileSync(input, 'utf8')))
const ast = await openapiTS(doc)
fs.mkdirSync(path.dirname(output), { recursive: true })
fs.writeFileSync(output, astToString(ast), 'utf8')
console.log(`generated ${path.relative(root, output)} from ${input}`)
