export default {
  r2: {
    title: 'R2桶', description: '查看 Cloudflare R2 各账号的存储用量。',
    add: '添加账号', edit: '更新账号', remove: '移除账号',
    empty: '还没有接入 R2 账号', hint: '点击右上角添加账号，自动读取桶列表和存储用量。',
    name: '账号备注（选填）', idHint: '32 位 Cloudflare 账号 ID',
    permissions: 'API Token 需要 R2 和账号分析读取权限。App Key 和 Secret App Key 请填写 S3 访问密钥 ID 和密钥，需有桶的对象读写权限。',
    interval: '每 {minutes} 分钟刷新', minutes: '自动刷新间隔（1–1440 分钟）', checked: '上次刷新', free: '账号可用',
    keep: '已保存的令牌和密钥留空可保留。', endpointHint: '可选，填写桶的公开 HTTPS 地址。多桶可用 {bucket} 代表桶名。留空生成 1 小时有效的访问链接。',
    details: '详情', upload: '上传', start: '开始上传', link: '访问链接', privateLink: '访问链接（1 小时有效）', copy: '复制链接', copied: '已复制', copyManually: '请手动复制链接。',
    setup: '请先更新账号，补充 S3 访问密钥。', direct: '文件由浏览器直传到当前桶。请在桶的 CORS 设置中允许本站使用 PUT。',
    R2_SPACE: '请选择非空文件，并确认账号剩余空间足够、统计数据完整。', R2_TRANSFER: '上传失败，请检查 S3 权限和桶的跨域设置。',
    R2_BUSY: '该账号还有上传任务或临时素材，请稍后再移除。', R2_CONFIG: '请检查 S3 API、访问地址和密钥。', R2_EXPIRED: '上传已失效或已结束。',
    verify: '验证并保存', verifying: '正在验证…', duplicate: '账号已添加，请在对应账号下更新令牌。',
    confirmRemove: '确定移除 {name} 的接入信息？Cloudflare 上的桶和文件会保留。',
    count: '{count} 个桶', total: '账号总容量', used: '已使用',
    partial: '部分桶暂无统计，暂不计算总用量和占比。', noData: '暂无数据', noBuckets: '该账号下暂无桶',
    legend: '环图表示该桶占账号总容量的比例，所有桶共用 10 GB。点击查看详情或上传。',
    region: '存储地区', jurisdiction: '管辖区', storage: '默认存储类型', created: '创建时间',
    measured: '统计时间', objects: '对象数', uploads: '未完成的分段上传', payload: '文件数据', metadata: '元数据',
    failed: '读取或保存失败，请稍后重试。',
    R2_ACCESS: '请检查账号 ID、API 令牌和 R2 读取权限。', R2_ANALYTICS: '无法读取用量，请检查账号分析读取权限。',
    R2_KEY: '请先在服务器配置固定的 TOTP_ENCRYPTION_KEY。', R2_DECRYPT: '令牌无法解密，请更新账号。',
    R2_LIMIT: 'Cloudflare 请求过于频繁，请稍后刷新。', R2_API: '无法读取 Cloudflare 数据，请稍后刷新。',
    R2_MISSING: '账号已移除，请刷新页面。', R2_INPUT: '请填写正确的账号 ID 和 API 令牌。'
  }
}
