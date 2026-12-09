# 三网优化

管理员菜单「三网优化」管理 `cn.dontblockme.men`。右上角设置可填写搬瓦工 API Key、查询间隔（1–1440 分钟）和直连阈值（GiB）。VEID 固定为 `2252241`，搬瓦工地址为 `144.34.146.235`；不在源码内保存实际密钥。

已于 2026-12-09 随 `0.2.28-tokenfree.dev.13` 上线。当前默认每 5 分钟查询，阈值 100 GiB；搬瓦工 API Key 已通过管理员接口加密保存，Cloudflare 凭据已配置。

页面展示每月额度、已用/剩余流量、下次重置时间、当前线路及下次查询时间。页面刷新只读取已保存状态，不额外调用搬瓦工接口。后台任务不依赖浏览器保持打开；密钥复用现有 AES 加密器保存，不回传前端。

## 切换规则

- 剩余流量严格低于阈值时切到主站直连，记录当时的下次重置时间。额度恰好等于阈值不触发切换。
- 直连期间，剩余流量恢复或修改阈值都不会提前回切。
- 到记录的重置时间查询一次。如果 API 的下次重置时间尚未向后更新，或查询失败，继续直连，每 30 分钟再查。
- 确认 API 的下次重置时间向后更新且在未来，剩余额度也达到阈值后，切回搬瓦工。
- 等待状态及下次查询时间保存到数据库，服务重启、修改设置及多实例运行不会绕过半小时等待。
- 只修改这一个域名现有 A 记录的地址，保留 TTL 等其他设置。记录必须唯一，关闭 Cloudflare 代理，且当前地址为搬瓦工或已配置的主站地址。额外的 AAAA/CNAME、其他地址或查询失败会在页面显示错误，不据此切换线路。

后台每 15 秒检查是否到查询时间，因此实际查询最多晚约 15 秒。DNS 缓存和已有连接使切换不能立即覆盖所有用户，应预留流量余量。

## 切换通知

设置中配置「剩余流量预警阈值」（GiB），开启预警时须高于实际直连切换阈值。切换主站直连可选择预警、开始切换、切换完成三个阶段；切回三网优化可选择开始切换、切换完成。各阶段独立勾选浏览器通知、群通知并填写内容。默认均不勾选；内容留空时使用系统说明，填写后仍会补充剩余流量或切换状态。浏览器通知发送给已开启通知的订阅设备；群通知使用现有 push-notifier 的群配置，直接发送填写的内容。

预警不再使用时间预测。成功查询到剩余流量严格低于预警阈值、但尚未触发直连时发送，每个账期最多一次，首次查询即可预警，服务重启不重复。如果一次查询已经低于实际切换阈值，直接进入切换，不补发已经失去意义的预警。旧版提前时间设置及待发送的时间预警停用；保留原有渠道和内容，新增开始通知默认关闭。

开始通知在确认域名需要变更、即将提交修改时发送；同一次切换失败重试不会重复通知。完成通知在 Cloudflare 确认域名切换成功后发送，不代表所有客户端 DNS 缓存已刷新。通知失败不阻止切换；待发送通知及去重标识保存到数据库，通知服务失败每 5 分钟重试。切换完成后不补发开始通知，已切直连、流量恢复或账期结束后不补发预警。发送错误显示在管理页面。浏览器和群的已送达记录由现有通知服务去重；部分失败或不确定结果遵循该服务的记录，不强行重复发送。

后端容器增加以下配置，地址需从后端容器可达，凭据与现有通知服务的 `PUSH_NOTIFY_TOKEN` 一致：

```yaml
three_network_optimization:
  push_url: "http://push-notifier:8091"
  push_token_file: "/run/secrets/push-notify-token"
```

也支持 `push_token` 直接配置，以及对应的 `THREE_NETWORK_OPTIMIZATION_PUSH_URL`、`THREE_NETWORK_OPTIMIZATION_PUSH_TOKEN_FILE`、`THREE_NETWORK_OPTIMIZATION_PUSH_TOKEN` 环境变量。凭据只保存在服务器配置中，不通过管理接口返回。此配置不会自动修改已部署的容器。

## 服务器配置

后台容器的 `config.yaml` 增加：

```yaml
three_network_optimization:
  direct_ip: "15.204.65.44"
  cloudflare_api_token_file: "/run/secrets/three-network-cloudflare-token"
```

等效环境变量为 `THREE_NETWORK_OPTIMIZATION_DIRECT_IP`、`THREE_NETWORK_OPTIMIZATION_CLOUDFLARE_API_TOKEN_FILE`。也可通过 `THREE_NETWORK_OPTIMIZATION_CLOUDFLARE_API_TOKEN` 直接提供 Token。配置文件路径按容器内部填写。

主站现有 Cloudflare Token 位于宿主机 `/etc/tokenfree-acme/cloudflare-token`，已复制到受限目录 `/etc/sub2api-three-network/cloudflare-token` 并只读挂载到上面的容器路径。凭据需对 `dontblockme.men` 有区域读取和 DNS 读取/修改权限；不需要其他域名的写权限。

主站和搬瓦工均已验证接受 `cn.dontblockme.men` 的 HTTPS 请求，证书有效，搬瓦工回源指向当前主站。该域名现有配置只开放模型接口，网站根路径返回 403 是既有行为。

缺少 DNS 凭据或主站地址时，页面仍能查询流量并显示配置提示，域名不切换。

## HTTPS 自动续期

搬瓦工的 HAProxy 只转发 TCP，HTTPS 在主站结束；两条线路实际使用主站的同一份 Let's Encrypt 证书，不在搬瓦工保存或续期证书。

`cn.dontblockme.men` 改用 Cloudflare DNS 验证续期，不依赖 A 记录当前指向。现有 `acme-renew.timer` 每日运行，由 systemd `LoadCredential` 提供现有 Cloudflare Token。续期后先验证 OpenResty 配置，再平滑重载。

相关文件：`deploy/ops/renew-acme-certificates.sh` 安装为 `/usr/local/sbin/renew-acme-certificates`，`acme-renew-cloudflare.conf` 安装为 `acme-renew.service.d/cloudflare.conf`。`reload-openresty-after-acme.sh` 同时安装到既有重载路径 `/usr/local/sbin/reload-openresty-after-acme`、`/usr/local/sbin/reload-openresty-cn-dontblockme`，修复迁服后路径缺失的问题。

本次已通过 DNS 验证成功签发并安装新证书，有效期到北京时间 2027-03-09 05:09；续期服务完整运行成功，定时器保持启用。计划于 2027-02-07 后自动续期，具体执行时间取决于每日定时检查。

## 本次验证

- 后端切换测试通过，覆盖阈值相等/低于阈值、重置时间延迟或提前更新、查询失败、服务重启、修改设置、倍率换算、DNS 写入失败和多实例互斥。
- 页面、菜单及中英文文案的 20 项测试通过，类型检查、相关文件 ESLint、前后端正式构建和生产环境文案插值检查通过。
- 只读查询确认 Cloudflare 当前只有一条 `cn.dontblockme.men` A 记录，地址 `144.34.146.235`、代理关闭、TTL 自动。
- 通过管理员用户 2 临时提高阈值，确认后台将真实 A 记录从 `144.34.146.235` 改为 `15.204.65.44`；测试后恢复正常阈值及本次测试前的等待状态，由后台将真实 A 记录切回搬瓦工。代理状态和 TTL 保持原值。
- 仅使用用户 2 的 API Key 请求两条线路的 `/v1/models`，均返回 200；两条线路证书指纹一致且校验成功。没有提交模型生成请求或查询任何用户任务。
- 测试未修改供应商流量重置时间；真实账期重置尚未发生，届时的自动回切仍需由后台实际执行。半小时等待规则已经隔离测试覆盖。
