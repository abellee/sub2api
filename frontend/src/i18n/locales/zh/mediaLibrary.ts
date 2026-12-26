export default {
  mediaLibrary: {
    copyTaskID: '复制任务 ID', upstreamRetentionHint: '链接有效期由上游决定，请及时下载保存。',
    title: '我的作品', loadMore: '加载更多',
    description: '查看生成进度，预览和下载图片或视频。',
    taskID: '任务 ID', createdAt: '创建时间', completedAt: '完成时间', status: '状态', taskProgress: '进度', files: '作品', save: '下载',
    states: { queued: '排队中', submitting: '提交中', processing: '生成中', downloading: '处理中', recovery_required: '待确认', succeeded: '成功', failed: '失败', interrupted: '已中断' },
    updateError: '进度更新失败，正在重试。',
    refresh: '刷新作品', clearAll: '清空全部', filter: '作品类型', all: '全部', image: '图片', video: '视频',
    retentionHint: '到期自动清理，请及时保存', noExpiry: '长期保存', expired: '已到期，等待清理',
    retentionDurationHint: '文件保留 {minutes} 分钟，到期自动清理，请及时保存', retentionForever: '文件永久保留，不会到期自动清理',
    retentionNoExpiry: '文件不按保留时长清理', diskPressureHint: '磁盘占用超过 {percent}% 时，可能提前清理图片',
    remaining: '剩余 {time}', days: '{count}天',
    empty: '这里还没有任务', emptyHint: '提交图片或视频任务后，可在这里查看进度和结果。',
    loadError: '作品加载失败，请重试。', deleteError: '删除未完成，文件仍保留在列表中，请重试。',
    clearTitle: '清空全部作品？', deleteTitle: '删除文件',
    clearConfirm: '将立即删除全部图片和视频，包括尚未加载的作品，删除后无法恢复。',
    deleteConfirm: '将立即删除此文件，删除后无法恢复。', deleteNow: '立即删除',
    clearing: '正在清空作品', clearFinished: '清理完成', progress: '已处理 {done} / {total}',
    deletedCount: '已删除 {count} 个文件', failedCount: '{count} 个文件删除失败，可重试。',
    busyCount: '其中 {count} 个文件仍在传输，请停止下载或预览后重试。',
    collecting: '正在获取全部作品…', clearIncomplete: '清理未完成', clearLoadError: '未能获取全部作品，尚未开始删除，请重试。',
    batchHint: '每批删除 10 个文件，请保持页面打开。', preview: '作品预览', previous: '上一个作品', next: '下一个作品',
    download: '下载文件',
    previewTools: '预览工具', zoomIn: '放大', zoomOut: '缩小', rotate: '顺时针旋转', resetView: '重置缩放和旋转',
    openPreview: '预览 {name}', previewError: '缩略图暂不可用，点击重试预览', generatedFile: '生成的作品'
  }
}
