# payd 独立收款服务

主站复用易支付的二维码模式。payd 默认使用支付宝电脑网站支付，也支持支付宝当面付和微信支付 API v3 Native，收款币种为人民币。每个实例服务一个主站商户，每个渠道配置一个收款账户。主站负责余额和订阅入账，payd 无需主站数据库或管理员密钥。

## 配置与启动

1. 复制 `.env.example` 为 `.env`。设置商户编号 `PAYD_PID`，生成一个至少 32 字符的随机密钥存入 `PAYD_KEY_FILE` 指向的文件。密钥和证书均放在构建目录外。示例中的容器路径对应下方只读挂载。
2. 配置至少一个渠道。填入对应的应用 ID 即启用。支付宝需要卖家 ID、应用私钥和支付宝公钥，使用 RSA2 公钥模式。微信需要商户号、商户证书序列号、商户私钥、微信支付公钥及其 ID、32 字节 API v3 密钥。私钥使用 PKCS#8 PEM，公钥使用 PKIX PEM。两种渠道都连接正式环境。
3. `PAYD_PUBLIC_URL` 为支付服务的 HTTPS 外部地址。只将下表中启用渠道所需的公网路径转发到服务，保留原始请求体和微信签名头。`PAYD_NOTIFY_URL` 固定为主站的 HTTPS 易支付回调地址。`PAYD_TTL` 默认 30 分钟，和主站订单有效期保持一致。
4. 在仓库根目录执行以下命令。示例绑定本机回环地址，容器内进程使用 UID 1000，确保密钥可读、数据目录可写。主站若也运行于容器中，可使用专用容器网络和服务名访问。

```sh
docker build -f Dockerfile.payd -t sub2api-payd:local .
docker run -d --name payd --env-file payd/.env \
  -v /srv/payd/secrets:/run/secrets:ro -v payd-data:/data \
  -p 127.0.0.1:18200:18200 sub2api-payd:local
```

## 主站设置

在管理后台添加易支付实例，选择二维码模式，只启用已配置的 `alipay` 或 `wxpay`。商户编号和密钥与 payd 一致，API 地址填写主站能访问的内网地址，异步通知地址等于 `PAYD_NOTIFY_URL`。同步返回地址填写主站的 `https://主站域名/payment/result`。关闭退款功能。当前未提供弹窗收银台、H5、JSAPI 或退款。

### 支付宝电脑网站支付

- 确认正式应用已开通电脑网站支付，保留 `PAYD_ALIPAY_MODE=page`。主站易支付实例仍选「二维码」以调用 `/mapi.php`。接口只返回 `payurl`，主站会打开支付宝收银台。不要选「弹窗」，该选项会调用 `/submit.php`。
- 支付宝通过 `alipay.trade.page.pay` 打开收银台。浏览器回跳时，payd 只转回下单时保存的主站结果页，保留原订单号和恢复参数。返回链接在订单过期一小时后失效。回跳不会触发入账，用户关掉网页也可以通过异步通知或查单确认收款。
- 只有单独开通当面付时才选择 `PAYD_ALIPAY_MODE=precreate`。此模式和微信 Native 均返回 `qrcode`。两种支付宝模式不会自动切换。

### 路由

| 范围 | 请求 | 用途 |
| --- | --- | --- |
| 公网 | GET /return/alipay/{id} | 电脑网站支付返回主站结果页 |
| 公网 | POST /notify/alipay | 支付宝验签和收款确认 |
| 公网 | POST /notify/wxpay | 微信验签、解密和收款确认 |
| 内网 | POST /mapi.php | 易支付签名表单下单，返回 trade_no 及 payurl 或 qrcode |
| 内网 | POST /api.php?act=order | 表单传入 act、pid、key、out_trade_no，返回 status 和 money |
| 内网 | GET /health | 服务和数据库连通性 |

易支付查单客户端会将密钥同时放入网址和请求体。商户接口仅允许主站访问，跨机器使用加密连接，代理、监控和日志不要记录请求参数。不要把整个服务代理到公网。

## 订单与异常处理

- 金额以分保存。同一主站订单号只向渠道下单一次，重复请求复用有效收银台链接或二维码。上游超时后保留原单查账，勿自动换单号重付。
- 回调和主动查单共用同一条付款记录。核对渠道、订单、金额及交易号后写入支付结果并安排通知。回调延迟时仍接受真实付款。创建后约一分钟补查，之后约每五分钟补查，直到到期一小时后。主站可随时主动查单。
- 主站返回 HTTP 200 和 `success` 后结束通知。其他情况从 5 秒开始退避，最长间隔一小时，重启后继续。网络中断可能导致重复通知，主站按订单号去重。发现持续重试时核查主站回调和入账日志。
- 单实例运行，持久化整个 `/data` 目录。备份使用 SQLite 在线备份或停机后复制整个目录。一个库绑定一个商户编号，切换账户前先处理完在途订单。`orders.number` 是主站订单号，`trade` 是 payd 发给渠道的订单号，`txn` 是渠道交易号，`delivered` 表示主站已确认接收。

## 检查和发布

在 `payd` 目录运行 `go vet ./...`、`go test -race ./...` 和 `bash test-compat.sh`。离线测试使用临时密钥和模拟支付响应，兼容测试直接使用本仓库的易支付客户端。

`.github/workflows/release-payd.yml` 在推送 `codex/payd` 时测试和构建，不发布。正式发布从该分支推送 `payd-vX.Y.Z` 标签，构建 Linux amd64 和 arm64 镜像，上传 `ghcr.io/abellee/sub2api-payd`。仓库配置 Docker Hub 凭据时同步上传。预发布版本不更新 `latest`。工作流进入默认分支后也可手动运行，默认关闭发布。不会触发主站版本发布。
