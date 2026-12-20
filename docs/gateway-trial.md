# 文本网关试运行与切回

默认使用内置网关。试运行用同一个后端镜像启动第二个进程，设置 SUB2API_ROLE=gateway。两个进程的依赖分别由 Wire 组装。独立网关只在本机回环地址监听，不开放公网端口。当前只支持一台主机、一个独立网关和一套 Redis 分流策略。

## 紧急切回

在管理后台打开「网关管理」，点击「立即切回内置网关」。站点启用二次验证时按提示验证。后台不可用时，在装有 gatewayctl 且能读取同一份 Redis 配置的环境执行以下命令。命令不依赖独立网关存活。

    gatewayctl switch builtin
    gatewayctl status

返回的 mode 应为 builtin。用独立网关的 total 和 active 查看还有多少旧请求。不要在请求未结束时强制停止容器。切回不会搬迁正在进行的流，也不会撤销已发生的上游消费或写入。若网关已崩溃，先按请求 ID 核对计费与上游处理状态，不自动重放。

如果 Redis 不可用或分流模块本身故障，从前端 Nginx 移除试运行 include 的挂载并按原发布流程切回前端。保留原后端，待存量连接和计费队列处理完再停止独立进程。Redis 恢复后执行一次 switch builtin 再启用试运行配置。

## 首次部署

1. 使用同一提交构建 Dockerfile.backend、Dockerfile.frontend。业务后端继续使用默认角色并设置 CONCURRENCY_SKIP_STARTUP_CLEANUP=true，避免滚动时清除其他进程仍在使用的并发记录。保留内置网关的完整容量。gatewayctl 位于后端镜像的 /usr/local/bin 下。
2. 用部署环境现有的私密配置准备 GATEWAY_ENV_FILE，确保 PostgreSQL、Redis 逻辑库、加密配置、代理信任和审计客户端配置与业务后端一致。确认共享的数据目录存在 model_pricing.json、内容安全扣费数据库及所需的配置文件。数据库迁移、价格下载、内容安全补偿、质量探测和定时清理由主站负责。独立网关订阅缓存变化，读取共享价格文件与 Redis 评分，独立运行处理请求所需的队列。不要把本机 SQLite 文件复制成两套。
3. 对使用 Linux 主机网络的前端，使用 deploy/split/gateway-trial.compose.yml。设置 GATEWAY_IMAGE、GATEWAY_ENV_FILE、BACKEND_DATA_DIR、GATEWAY_STATE_DIR 和 AUDIT_CONFIG_DIR。审计配置指向 /audit-client-config 下已有配置，独立进程的审计暂存目录、诊断端口和插件运行目录须单独使用。确认 8095 和 18125 仅用于本实例，UID 1000 有相应写权限。仓库通用的桥接网络示例不能直接使用主机回环地址。
4. 在独立网关上线前先执行 gatewayctl switch builtin。启动 gatewayd 后确认 gatewayctl status 返回 ready=true、restricted=true、mode=builtin。检查插件、审计和数据库连接，保留原后端健康检查。管理页显示的是 Redis 策略和网关心跳，不能代替入口的实际流量验证。
5. 只在同机前端容器中把 deploy/split/gateway-trial.conf 只读挂载到 /etc/nginx/sub2api-trial/gateway-trial.conf。按原发布流程校验 Nginx 配置并切换前端。未挂载时保持原路由。外层 OpenResty 配置无需变动。
6. 经过实际入口验证时，仅允许使用用户 2 的身份、Key 和任务。没有适用样本的项目记为未验证。开启前记录 total，开启后通过用户 2 的模型列表和计数变化确认分流。切回后确认新请求不再增加该计数。未经授权不要发起付费生成。

    gatewayctl switch users 2
    gatewayctl status
    gatewayctl switch builtin

## 后台查看模式和切回原因

「网关管理」顶部每 5 秒刷新一次。当前网关模式按生效的策略和心跳显示。混合模式会列出使用独立网关的用户或比例。下方表单只用于更改策略。若要确认前端代理是否把请求送到独立网关，请核对独立网关的接收计数。

切回后显示原因。连续 5 次本地 5xx 时默认展开最后一条，可查看另外四条的时间、请求 ID、客户端请求 ID、HTTP 状态码、错误码和原始错误。若账号选择、鉴权或计费服务将内部异常改写为通用提示，页面同时显示采集到的内部原因和客户端收到的错误。计费冲突显示计费请求 ID 和实际异常。健康检查失败时显示探测错误。进程突然停止或心跳过期而没有错误记录时，只显示已知原因。

错误详情仅保留本次切回记录，使用已有的错误响应采集，每份错误内容或响应最多采集 8 KiB，常见凭据会被遮盖。没有请求或响应的字段显示为横线。记录保存在 Redis 中，独立网关重启后仍可查看。重新启用试运行时清除。管理员接口与本机 `gatewayctl status` 均可查看详情。

## 费用预检与切回

两个进程要使用相同的 `billing.inflight_reservation` 配置和同一套 Redis。普通文本按 Token 计费时，单笔估价最多可比余额高 1 元。切回时，独立网关未结算的请求仍占用额度。若可用余额不足 1 元或无法覆盖下一笔预留，内置网关会返回 429。等原请求结算后再提交。固定费用不享受这 1 元的宽限。详见[费用预检](../backend/dev-docs/cost-guard.md)。

## 分流范围和故障处理

只接管 GET /v1/models、/backend-api/codex/models，以及 POST /v1/messages、/v1/messages/count_tokens、/v1/chat/completions、/v1/responses、/v1/embeddings、/backend-api/codex/responses 和配置中列出的无版本别名。按请求路径和方法判断，不检查模型能力。通过 Responses 等文本入口触发的工具仍随该入口处理。WebSocket、Gemini 原生、媒体专用入口、实时语音、管理接口及其他未列出的路由保留原样。

Nginx 在转发请求体前向本机独立网关发送不带请求体的分流查询。只有明确选中才送往独立网关。选择器未连接、超时或查不到用户时回到内置网关。分流查询与真正提交之间有很短的时间差，已经选定目标的请求不会重试。挂载期间即使选择内置模式也有一次本机分流查询。独立网关宕机时可卸载试运行配置消除查询开销。

每 2 秒检查 HTTP、数据库和 Redis，心跳有效期 6 秒。正常退出主动撤销本实例心跳。进程崩溃后状态显示可能滞后最多一个心跳有效期。重启、心跳超过有效期、连续 5 次本地 5xx 或计费请求指纹冲突均需手动重新开启。上游错误和用户余额不足不计入连续故障，即使后台将余额不足的返回码设为 503。普通重复记账被去重时不触发切回。指纹冲突表示需要核对，不证明实际发生重复扣费。

默认仅允许用户 2。未来正式放量需另行授权并将独立网关启动配置 GATEWAY_TRIAL_ALLOW_PUBLIC 改为 true。之后可在管理页选择用户、按用户固定比例分流或将支持范围内的请求全部切至独立网关。重启后须重新设置策略。每次更新独立网关前先切回内置并排空，避免重启打断流式请求。
