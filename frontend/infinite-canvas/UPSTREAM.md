# 固定上游与升级流程

- 来源：basketikun/infinite-canvas，https://github.com/basketikun/infinite-canvas
- 固定 commit：`ccb4d385f7fede517db5f16394c53aeb507ee3bb`
- 上游 VERSION：`v1.0.0`（仅描述固定源码版本，不表示本模块与其全功能兼容）。
- 许可：MIT，Copyright (c) 2026 basketikun，见 LICENSE（原文保留）。
- 本次参考原件：`/tmp/sub2api-infinite-canvas-inspect`，只读，未修改。

## 实际复用的交互代码

`src/infinite-canvas.tsx` 裁剪自上游 `packages/workbench/src/components/canvas/infinite-canvas.tsx`：保留真实光标锚定滚轮缩放公式、pointer capture 平移、requestAnimationFrame 视口调度、网格随视口变换、导航边界、Space/Control 临时工具逻辑和事件清理。

适配改动：移除主题 store/上游路径依赖与 Tailwind；固定轻量背景样式并使用本模块类名；键盘监听从 window 改到可聚焦画布，避免干扰 Vue 表单；不改 document.body 光标；样式置于独立 Shadow Root。其余宿主适配、节点编辑、Blob 生命周期与严格导入器为本地边界实现。

导入格式核实入口：
- `packages/shared/src/work-archive.ts`：v4 ZIP、works.json、entry 和 preferences。
- `packages/shared/src/canvas/schema/canvas.ts`：schemaVersion 1 文档与节点。
- `packages/shared/src/canvas/schema/node-specs.ts`：默认“文本”、idle、14px。

原 web app、monorepo packages、所有广告/赞助素材、Agent/MCP、渠道/凭据/对象存储/本地代理配置、model runtime、plugin SDK/插件系统、路由、统计、服务部署、原 workspace 和锁文件已全部移除，未保留死文件归档。独立运行依赖只有 react/react-dom/fflate；原 LICENSE 不改。

## 升级

1. 在另一个只读检视副本固定新 commit，记录 VERSION 和许可，不能追浮动分支自动更新。
2. 比较上述三个格式入口与画布交互文件。新格式默认拒绝；只在能无损映射当前 CanvasNode 契约并补拒绝测试后明确支持，不能宽松兼容丢数据。
3. 只移植需要的画布交互，不重新拷入渠道、插件、代理、广告、网络或存储子系统。
4. 在本目录更新必要依赖与 pnpm9 锁文件，运行 frozen install、test、build，核对 dist 仅一个 ES 模块、样式内嵌、无外部运行时请求。
5. Vue 宿主另行完成集成/浏览器检查；保持媒体/生成只经过本站授权边界。不得把本模块单测通过当作网关、配额或服务端集成通过。
