export default {
  gatewayTrial: {
    title: '网关管理', description: '切换文本接口和模型列表的新请求。正在进行的请求继续由原实例处理。',
    version: '版本', versionMissing: '独立网关未上报版本，请核对部署镜像。',
    versionMismatch: '两个网关的版本或提交不同，请核对独立网关是否已同步。',
    mode: '当前网关模式', mixed: '内置网关 + 独立网关', configure: '更改分流策略',
    reason: '切回原因', manual: '已手动切回内置网关。', trigger: '相关错误',
    requestID: '请求 ID', clientID: '客户端请求 ID', code: '错误码', raw: '原始错误内容',
    response: '返回给客户端的错误', truncated: '内容已截断', empty: '未返回错误内容', privacy: '敏感凭据已遮盖。重新开启独立网关后清除本次记录。',
    builtin: '内置网关', standalone: '独立网关', users: '指定用户', canary: '按用户比例',
    wave: '波浪式切换', startWave: '启动波浪式切换', waveActive: '波浪策略已生效', target: '独立网关目标用户占比',
    wavePlan: '每 {minutes} 分钟升一档，{steps}，到顶保持。', nextWave: '下一波', waveComplete: '已完成全部波次，保持 100%。',
    waveHint: '从第一档开始，关闭页面后仍会继续。切回内置网关或更换策略会停止切换。',
    switchAll: '全部切至独立网关', trial: '让用户 2 试用', all: '全部可分流请求',
    ready: '独立网关在线', offline: '独立网关未就绪', traffic: '实际请求量', active: '正在处理', last_minute: '近 60 秒接收', total: '本次启动累计接收',
    share: '独立网关请求占比（近 60 秒）', refreshHint: '每 5 秒刷新。仅统计可分流接口收到的请求，包括失败请求。没有请求或数据不可用时占比显示为 —。',
    canaryHint: '同一用户固定走同一网关。用户的请求量不同，实际请求占比可能与设定比例不同。',
    restricted: '当前部署仅允许用户 2 试用。开启 GATEWAY_TRIAL_ALLOW_PUBLIC 并重建独立网关后，可使用其他策略。',
    scope: '仅影响文本接口和模型列表。媒体、WebSocket 和其他接口仍由内置网关处理。',
    manualOnly: '自动切回已暂停。出现故障时，请手动切回内置网关。', warning: '独立网关告警',
    health_failed: '独立网关健康检查失败，心跳已过期。',
    expired: '独立网关重启或心跳过期。', local_errors: '独立网关连续 5 次出现本地 5xx 错误。',
    scope_changed: '当前部署不支持已选策略，命中的请求会失败。请重新选择策略或手动切回。',
    billing_conflict: '发现计费请求冲突，请核对账单。',
    rollback: '立即切回内置网关', apply: '应用分流策略', saved: '分流策略已更新', failed: '无法读取或更新网关状态',
    ids: '用户 ID（用逗号分隔）', percent: '用户比例（1–99%）', confirm: '确认将以下范围的新请求交给独立网关？',
    refresh: '刷新'
  }
}
