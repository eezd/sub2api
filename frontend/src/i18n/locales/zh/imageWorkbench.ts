export default {
  imageWorkbench: {
    canvas: {
      title: '无限画布', projects: '项目', unsaved: '未保存画布', name: '项目名称', new: '新建画布', save: '保存', delete: '删除画布', import: '导入项目', add: '添加到画布', dirty: '有未保存的更改', untitled: '未命名画布', reload: '重新加载画布',
      importHint: '主动选择上游纯文字 v4 ZIP 项目导入；外部媒体和未知格式会被拒绝，不会读取或覆盖浏览器原数据。',
      discard: '放弃尚未保存的画布更改？', deleteConfirm: '删除此画布？其他地方使用的媒体会保留。', invalid: '项目无效：名称须为 1–100 个字符，节点最多 500 个；导入项目仅支持纯文字。',
      overQuota: '工作区已超额。已有数据仍可读取和删除；禁止上传、导入、生成及增加占用的保存，仍可保存不增加空间的修改。'
    },
    admin: { title: '无限画布管理', hint: '容量覆盖画布数据和去重后的工作区媒体。下调限额不会删除已有数据。', search: '搜索用户', user: '用户', usage: '已使用 + 预留', limit: '容量（字节，0–1 TiB）', actions: '操作', lowerWarning: '限额低于当前用量与预留之和。原数据将保留，但禁止新增占用。是否继续？', empty: '没有匹配用户', pages: '分页', previous: '上一页', next: '下一页', forbidden: '仅管理员可访问' },

    loading: '加载中…',
    fullscreen: '全屏工作区', exitFullscreen: '退出全屏',
    title: '生图工具台', intro: '本站渠道 · 选择自己的密钥与模型，用文字和参考图创作图片。',
    refreshModels: '刷新模型列表', unusedDrafts: '尚未使用的上传图片（仍占空间）', add: '添加', deleteDraft: '删除',
    key: 'API 密钥', selectKey: '请选择自己的密钥', protocol: '接口协议', model: '模型', selectModel: '请选择模型',
    modelHint: '模型列表不代表每个模型都支持生图，具体能力和参数以所选分组为准。',
    prompt: '提示词', promptPlaceholder: '描述希望生成的内容，最多 8000 字', size: '尺寸', quality: '质量', ratio: '画面比例', resolution: '分辨率',
    auto: '自动', low: '低', medium: '中', high: '高', count: '生成数量',
    references: '参考图', upload: '上传图片', referenceHint: '支持上传、拖拽或在此粘贴 PNG / JPEG / WebP；每张最多 20 MiB，最多 5 张。',
    removeReference: '移除参考图', referenceCount: '参考图最多 5 张，请先移除部分图片。', fileError: '请选择非空的 PNG、JPEG 或 WebP 图片，单张不超过 20 MiB。',
    storage: '工作区空间 {used} / {limit} MB，正在预留 {reserved} MB（与 Chat 分开）',
    reserveHint: '本次最多预留 {size} MB，完成后按实际大小计算；空间不足时请先清理历史或参考图。',
    generate: '开始生成', processing: '处理中…', running: '后台生成中', waiting: '等待生成结果…',
    billingNotice: '按所选密钥分组正常计费。离开页面后任务继续；失败不自动重试，取消也可能已产生费用。',
    results: '生成结果', empty: '输入提示词并选择模型，即可开始创作。', resultAlt: '生成图片 {n}', download: '下载', useReference: '作为参考图', reuse: '复用参数',
    cancel: '取消任务', cancelling: '正在取消，请等待任务结束；上游可能已经计费。',
    history: '生成历史', noHistory: '暂无生成历史', more: '加载更多', delete: '删除记录和独占图片', retryDelete: '重试删除',
    deleteConfirm: '删除此任务及仅被它使用的图片？已被其他任务引用的图片会保留。', close: '关闭', preview: '图片预览',
    checkSubmission: '核对本次提交（不会重复生成）', networkError: '请求失败，请检查网络后重试。',
    status: { running: '生成中', pending: '等待中', complete: '已完成', partial: '部分成功', failed: '失败', cancelled: '已取消', interrupted: '已中断' }
  }
}
