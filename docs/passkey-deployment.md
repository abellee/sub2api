# Passkey 多域名配置与部署

已于 2026-12-05 随 `0.2.27-tokenfree.dev.8` 应用配置并启用。四个 HTTPS 地址均已验证公开开关开启；真实 Passkey 绑定和浏览器签名仍需用户本人完成。后续发布保留线上现有配置，不重新覆盖暂存配置。

配置文件：[deploy/passkey.tokenfree.yaml](../deploy/passkey.tokenfree.yaml)。必须随本轮多域名代码一起部署，不能单独交给旧版本：旧版本只允许一个主域名，会拒绝启动。

## 域名与绑定

| 登录网址 | Passkey 所属域名 |
| --- | --- |
| https://llmfree.work、https://www.llmfree.work | llmfree.work |
| https://tokenfree.dev、https://www.tokenfree.dev | tokenfree.dev |

两个主域名需要分别绑定一次；同一主域名及 www 共用。原有账号密码登录保留。只允许表中四个完整 HTTPS 来源，不允许其他子域名，不从请求 Host 或转发头自动添加可信来源。

## 首次应用、调整或回退

1. 将配置中的 `webauthn` 段合并到生产 `/app/data/config.yaml` 对应的宿主文件；备份原文件，保留其余数据库、Redis、JWT 等配置。若使用环境变量，核对没有旧的 `WEBAUTHN_*` 覆盖此段。
2. 当前主站为 `15.204.65.44`；生产数据挂载目录为 `/opt/sub2api-services/incoming/rootfs/opt/1panel/apps/sub2api/sub2api/data`。部署前重新核对容器挂载和配置文件，不能把旧地址当作当前状态。
   首次部署准备文件放在 `/root/sub2api-passkey-pending-20261204/`，不会被运行中的程序读取。若当前配置与该目录记录的原始哈希不同，必须重新合并，不能覆盖后续配置修改。
3. 先保持数据库设置 `passkey_enabled=false`，用新代码和配置启动临时实例；核对四个来源的域名选择、数据库与 Redis 连接和健康状态，再沿用既有流程切换流量、排空旧请求。
4. 正式与临时实例都使用新代码和相同配置后，再启用系统设置中的 Passkey 登录。若数据库还没有该设置，配置启用后代码会默认开启，所以应在启动新实例前明确写入 `false`，避免新旧实例行为不一致。
5. 仅用用户 2 做发布验收。绑定和真实浏览器签名需要用户本人完成，不能借其他用户的凭据或任务。没有样本的项目标记未验证。
6. 回退时先关闭 Passkey 登录，再恢复旧配置和旧版本；不能让旧版本读取含第二主域名来源的配置。不要清空 Redis 或修改 JWT 密钥。

临时验证信息仍存 Redis，有效期 5 分钟且只能使用一次；长期凭据存 PostgreSQL。新旧实例共用两者，支持验证开始和结束由不同实例处理。
