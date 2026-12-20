export default {
  gatewayTrial: {
    title: '网关管理', description: '切换文本接口和模型列表的新请求。正在进行的请求继续由原实例处理。',
    mode: '当前分流策略', builtin: '内置网关', standalone: '独立网关', users: '指定用户', canary: '按用户比例',
    ready: '独立网关在线', offline: '独立网关未就绪', active: '进行中', total: '本次启动已接收',
    restricted: '试运行仅限用户 2，其他用户继续走内置网关。', scope: '媒体、WebSocket 和其他接口仍由内置网关处理。',
    expired: '独立网关重启或心跳过期，已切回内置网关。', local_errors: '独立网关连续出现本地错误，已自动切回。',
    billing_conflict: '发现计费请求冲突，已自动切回。请核对账单。',
    rollback: '立即切回内置网关', apply: '应用分流策略', saved: '分流策略已更新', failed: '无法读取或更新网关状态',
    ids: '用户 ID（用逗号分隔）', percent: '用户比例（1–99%）', confirm: '确认将以下范围的新请求交给独立网关？',
    route: '前端代理需要启用试运行配置。可通过已接收数量核对流量。', refresh: '刷新'
  }
}
