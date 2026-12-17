# Sub2API 独立 React 画布

这是供 Vue 工作台挂载的内存中编辑器，不是原上游网站或服务。

## 构建和验证

Node >=22.12（Vite 7 要求），pnpm **9.15.9**。所有命令仅在本目录运行，独立锁文件，不引用或修改父项目依赖。

```sh
pnpm install --frozen-lockfile --prod=false
pnpm test
pnpm build
```

没有 pnpm 9 时可将命令前缀替换为 `npx --yes pnpm@9.15.9`。依赖安装需网络；**画布运行时没有网络请求**。宿主回调决定媒体的授权、代理和网络策略。

构建产物仅 `dist/index.js`：自含 React 19、单文件 ES 模块、内嵌 Shadow DOM 样式，无额外 CSS、资源、动态 chunk 或全局 React 依赖。不要仅复制源码入口到 Vue Vite 转译链，直接使用构建产物。构建已固定 production React，不依赖浏览器 `process`。

## 宿主契约

```ts
import { mount, parseProject } from './dist/index.js'

// 宿主容器必须有确定高度；挂载不清空容器已有内容。
const canvas = mount(element, {
  nodes: [{ x: 0, y: 0, width: 240, height: 160, text: 'Hello' }],
  onChange(nodes) { /* 宿主保存，失败显示错误；不要重发生成请求 */ },
  load: async (id) => /* 已认证的本站媒体加载函数，返回 Blob */ hostLoad(id),
  onReference(id) { /* 宿主更新生成表单引用 */ },
  locale: 'zh-CN', // zh* 中文，其他英文
})
canvas.setNodes(nextNodes) // 替换内容，不触发 onChange；验证失败抛错，原状态保留
canvas.destroy() // 幂等；释放 React、事件和所有已分配 object URL
const project = await parseProject(file) // 返回 {name,nodes}；失败抛错，不产生写入
```

准确类型见 `src/types.ts`：`CanvasNode={x,y,width,height,text?,asset_id?}`，`text` 和 `asset_id` 必须二选一。坐标及尺寸须有限、尺寸正数、最多500节点；不接受其他字段。`setNodes` 在 destroy 后抛 `CANVAS_DESTROYED`。边界传入和传出均复制，宿主的对象不被修改。locale 和所有回调在 mount 时固定；改变它们需要重新挂载。

空白拖动平移、鼠标滚轮以光标为锚点缩放（5%–500%）、文字/图片拖动、选中后右下角缩放、删除按钮或 Delete 键、添加文字、双击或按钮编辑文字、选中图片引用。文字作为纯文本渲染，不解释 HTML 或 URL。图片仅用宿主 Blob 分配的 object URL；允许 PNG/JPEG/WebP/GIF/AVIF，不渲染 SVG/HTML 或外链。宿主应按其媒体安全策略校验真实内容。加载失败明确显示错误，不自动重试。挂载期间 load Promise 不能取消（固定 API 没有 signal）；卸载后返回的结果会被忽略，不分配 URL。

顶栏 Key/模型/生成表单、文件上传、项目增删存、限额、鉴权、持久化和后端通信**全部归 Vue 宿主**。本模块不访问 fetch/XHR/WebSocket、localStorage/IndexedDB、路由、Service Worker、渠道、代理、插件或模型 API。

## 严格导入范围

只接受固定上游 commit 的实际导出 ZIP：唯一 `works.json`，`app: infinite-canvas`、`version: 4`、恰好一个 `kind: canvas`，文档 `schemaVersion: 1`。这是上游 `packages/shared/src/work-archive.ts` 的格式，而不是自创 JSON。输入/展开的 JSON 最大2,000,000字节，最多500节点，名称最多100字符。

初版只支持默认“文本”节点（或空标题）、`metadata.content` 纯文字，可带上游默认 `status: idle`、`fontSize: 14`。保留文字、坐标、尺寸、项目名称；上游标识、创建时间及视口偏好只校验，不作为宿主内容导入。

为避免有意义数据静默丢失，任何媒体（包括 ZIP 内媒体、外链或附件）、自定义文本标题/字体、生成历史/状态、批量文字候选、连线、聊天、插件数据、多项目包、未知字段或其他版本**整体拒绝**；不会取第一个项目、截断节点、转发外链或部分成功。不读取浏览器旧存储。宿主须在解析成功后另行校验容量并创建新项目，不覆盖当前项目。拒绝不代表原文件损坏，原件不变。

## 来源、裁剪与升级

见 [UPSTREAM.md](UPSTREAM.md)。MIT 原文和版权保留在 [LICENSE](LICENSE)。
