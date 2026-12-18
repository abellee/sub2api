export default {
  r2: {
    title: 'R2桶', description: '查看 Cloudflare R2 各账号的存储用量。',
    add: '添加账号', edit: '更新账号', remove: '移除账号',
    empty: '还没有接入 R2 账号', hint: '点击右上角添加账号，自动读取桶列表和存储用量。',
    name: '账号备注（选填）', idHint: '32 位 Cloudflare 账号 ID',
    permissions: '令牌需要该账号的 Workers R2 Storage 读取权限和 Account Analytics 读取权限。请使用 Cloudflare API Token，勿填写 S3 密钥。',
    verify: '验证并保存', verifying: '正在验证…', duplicate: '账号已添加，请在对应账号下更新令牌。',
    confirmRemove: '确定移除 {name} 的接入信息？Cloudflare 上的桶和文件会保留。',
    count: '{count} 个桶', total: '总容量', used: '已使用', unlimited: '不限',
    partial: '部分桶暂无统计，暂不计算总用量和占比。', noData: '暂无数据', noBuckets: '该账号下暂无桶',
    legend: '环图表示各桶占账号已用空间的比例。点击查看详情。',
    region: '存储地区', jurisdiction: '管辖区', storage: '默认存储类型', created: '创建时间',
    measured: '统计时间', objects: '对象数', uploads: '未完成的分段上传', payload: '文件数据', metadata: '元数据',
    failed: '读取或保存失败，请稍后重试。',
    R2_ACCESS: '请检查账号 ID、API 令牌和 R2 读取权限。', R2_ANALYTICS: '无法读取用量，请检查账号分析读取权限。',
    R2_KEY: '请先在服务器配置固定的 TOTP_ENCRYPTION_KEY。', R2_DECRYPT: '令牌无法解密，请更新账号。',
    R2_LIMIT: 'Cloudflare 请求过于频繁，请稍后刷新。', R2_API: '无法读取 Cloudflare 数据，请稍后刷新。',
    R2_MISSING: '账号已移除，请刷新页面。', R2_INPUT: '请填写正确的账号 ID 和 API 令牌。'
  }
}
