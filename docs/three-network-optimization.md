# 三网优化

管理员菜单「三网优化」管理 `cn.dontblockme.men`。右上角设置可填写搬瓦工 API Key、查询间隔（1–1440 分钟）和直连阈值（GiB）。VEID 固定为 `2252241`，搬瓦工地址为 `144.34.146.235`；不在源码内保存实际密钥。

页面展示每月额度、已用/剩余流量、下次重置时间、当前线路及下次查询时间。页面刷新只读取已保存状态，不额外调用搬瓦工接口。后台任务不依赖浏览器保持打开；密钥复用现有 AES 加密器保存，不回传前端。

## 切换规则

- 剩余流量严格低于阈值时切到主站直连，记录当时的下次重置时间。额度恰好等于阈值不触发切换。
- 直连期间，剩余流量恢复或修改阈值都不会提前回切。
- 到记录的重置时间查询一次。如果 API 的下次重置时间尚未向后更新，或查询失败，继续直连，每 30 分钟再查。
- 确认 API 的下次重置时间向后更新且在未来，剩余额度也达到阈值后，切回搬瓦工。
- 等待状态及下次查询时间保存到数据库，服务重启、修改设置及多实例运行不会绕过半小时等待。
- 只修改这一个域名现有 A 记录的地址，保留 TTL 等其他设置。记录必须唯一，关闭 Cloudflare 代理，且当前地址为搬瓦工或已配置的主站地址。额外的 AAAA/CNAME、其他地址或查询失败会在页面显示错误，不据此切换线路。

后台每 15 秒检查是否到查询时间，因此实际查询最多晚约 15 秒。DNS 缓存和已有连接使切换不能立即覆盖所有用户，应预留流量余量。

## 服务器配置

后台容器的 `config.yaml` 增加：

```yaml
three_network_optimization:
  direct_ip: "15.204.65.44"
  cloudflare_api_token_file: "/run/secrets/cloudflare-token"
```

等效环境变量为 `THREE_NETWORK_OPTIMIZATION_DIRECT_IP`、`THREE_NETWORK_OPTIMIZATION_CLOUDFLARE_API_TOKEN_FILE`。也可通过 `THREE_NETWORK_OPTIMIZATION_CLOUDFLARE_API_TOKEN` 直接提供 Token。配置文件路径按容器内部填写。

主站现有 Cloudflare Token 位于宿主机 `/etc/tokenfree-acme/cloudflare-token`，可以只读挂载到上面的容器路径。凭据需对 `dontblockme.men` 有区域读取和 DNS 读取/修改权限；不需要其他域名的写权限。

首次启用前确认主站和搬瓦工均接受 `cn.dontblockme.men` 的 HTTPS 请求，证书有效，搬瓦工回源指向当前主站。该域名现有配置只开放模型接口，网站根路径返回 403 是既有行为。已有主站配置包含此域名，但本次功能开发未更改线上解析、安装证书或部署。

缺少 DNS 凭据或主站地址时，页面仍能查询流量并显示配置提示，域名不切换。

## HTTPS 自动续期

搬瓦工的 HAProxy 只转发 TCP，HTTPS 在主站结束；两条线路实际使用主站的同一份 Let's Encrypt 证书，不在搬瓦工保存或续期证书。

`cn.dontblockme.men` 改用 Cloudflare DNS 验证续期，不依赖 A 记录当前指向。现有 `acme-renew.timer` 每日运行，由 systemd `LoadCredential` 提供现有 Cloudflare Token。续期后先验证 OpenResty 配置，再平滑重载。

相关文件：`deploy/ops/renew-acme-certificates.sh` 安装为 `/usr/local/sbin/renew-acme-certificates`，`acme-renew-cloudflare.conf` 安装为 `acme-renew.service.d/cloudflare.conf`。`reload-openresty-after-acme.sh` 同时安装到既有重载路径 `/usr/local/sbin/reload-openresty-after-acme`、`/usr/local/sbin/reload-openresty-cn-dontblockme`，修复迁服后路径缺失的问题。

## 本次验证

- 后端切换测试通过，覆盖阈值相等/低于阈值、重置时间延迟或提前更新、查询失败、服务重启、修改设置、倍率换算、DNS 写入失败和多实例互斥。
- 页面、菜单及中英文文案的 20 项测试通过，类型检查、相关文件 ESLint、前后端正式构建和生产环境文案插值检查通过。
- 只读查询确认 Cloudflare 当前只有一条 `cn.dontblockme.men` A 记录，地址 `144.34.146.235`、代理关闭、TTL 自动。
- 主站本地使用该域名验证 HTTPS 和 `/v1/models` 入口，证书校验成功；未携带 API Key 时返回 401。没有提交模型生成请求或查询任何用户任务。
- 未部署本次代码，未修改线上 DNS；真实切换及供应商实际账期重置尚未验证。
