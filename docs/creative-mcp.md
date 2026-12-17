# 创作 MCP（默认关闭）

在「MCP 中心 → MCP 接入」中选择一种方式连接创作服务。

- **一键安装**　点击「安装到 Codex」，在桌面端确认并发送预填指令。未自动填入时可展开「查看预填指令」手动复制。
- **命令行**　在已安装 Codex CLI 的电脑上复制并运行安装命令。未自动打开授权页时，运行 `codex mcp login tokenfree_mcp`。
- **手动安装**　复制创作 MCP 地址，在客户端中添加远程服务，选择 Streamable HTTP，保存并连接。

按浏览器提示登录并确认授权。平台管理工具使用下方「管理 MCP 接入」中的独立地址。

安装不会扣费。授权后每次生成直接使用账户余额，不逐单确认。用户可在「授权管理」中单独撤销授权。管理 MCP 和创作 MCP 的令牌不能互用。

选择「创作设置 → 跟随平台设置」可查看各类创作的默认模型、分辨率、画面比例和张数或时长。未配置画面比例时沿用模型默认值。页面按实际尝试顺序列出当前账号可用的首选分组、备用分组和各自的模型。只有任务尚未提交且满足切换条件时，平台才会依次尝试备用分组。切换模式会保留个人分组。

## 本地运行与接入

- 主站迁移 `292_creative_mcp.sql` 保存规则、个人偏好、操作和上传票据。先配好主站的媒体服务、媒体分组绑定、账号、价格、回调和文件下载地址。mediad 需要带本次新增的临时素材和任务找回接口。
- 主站 `MCP_PUBLIC_URL` 仍是原管理地址，例如 `https://example.com/api/v1/mcp`，不要加 `/media`。仅提供创作 MCP 时，设置 `MCP_MANAGEMENT_DISABLED=true`。主站和创作进程设置同一份独立随机 `CREATIVE_MCP_SECRET`（至少 32 字节），不可放入前端、客户端或日志。
- 创作进程 `CREATIVE_MCP_MAIN_URL` 是主站内网根地址，例如 `http://127.0.0.1:8080`；跨主机使用受保护的 TLS 链路。`CREATIVE_MCP_LISTEN` 默认 `127.0.0.1:8098`。如需允许浏览器跨站请求，使用逗号分隔的 `CREATIVE_MCP_ORIGINS` 指定可信来源，并在反代处理对应 CORS 预检和响应头。
- 在 `backend` 目录运行 `go run ./cmd/creativemcp`，也可用 `go build -o creativemcp ./cmd/creativemcp` 单独构建。依赖项目已有的官方 `modelcontextprotocol/go-sdk`、Gin、PostgreSQL、Redis 和 Vue 3 等。无需给创作进程提供数据库、上游账号或用户 API Key。
- `/healthz` 仅检查进程存活。公网只把创作路径转给独立进程，无需开放 8098。保留主站 OAuth、`/.well-known/`、授权页、用户上传地址及管理 MCP 的原有路由。示例（同机 Nginx）：

```nginx
location = /api/v1/mcp/media {
    proxy_pass http://127.0.0.1:8098;
    proxy_set_header Host $proxy_host;
    proxy_http_version 1.1;
    proxy_buffering off;
    proxy_read_timeout 70s;
    client_max_body_size 1m;
}
location ^~ /api/v1/internal/creative/ { return 404; }
```

只允许独立进程从内网访问主站 `/api/v1/internal/creative/`。公网入口应限制请求速率。登录用户上传页 `/settings/mcp?upload=...` 对应的 `/api/v1/user/mcp/upload/` 需要允许 10 MiB 图片请求体。

创作服务监听本机时，转发给它的 `Host` 必须是本机地址。用 `$proxy_host` 传入 `127.0.0.1:8098`，不要沿用站点的 `$host` 或 `$http_host`，否则授权后初始化会返回 403。OAuth 的公开地址仍用公网域名。浏览器需要发送 `Origin` 时，在 `CREATIVE_MCP_ORIGINS` 中列出允许的来源。

上线验收要通过公网地址连接。未授权返回 401 只说明能发现 OAuth 入口。用用户 2 授权后，确认初始化成功、工具列表包含 `media_generate_image`，并调用 `media_list_models` 检查主站响应。获准真实生图时，再提交一张图，用原操作编号查询到完成并下载打开。

## 管理员操作

1. 进入「媒体服务 → 创作 MCP」。选择启用的文生图、图片编辑、文生视频、图生视频，分别填写默认模型、分辨率、张数或秒数，以及可选比例。
2. 按操作添加规则，指定模型、通用或具体分辨率、主分组。需要时开启备用并排序。备用组默认沿用规则模型，也可单独指定该组支持的模型。例如主组用 gpt-image-2.5-flare，备用组用 muse-image-2.0。平台仍按规则模型匹配，切换时保留操作和分辨率，按实际分组和模型估算费用并记录任务。将备用组移至首位会同时切换规则模型，请核对默认模型。勾选“允许用户自选”才会向有权限的用户提供本规则内的分组及各组实际模型，不勾选自动备用也可允许自选。仅选择已启用媒体绑定的余额分组，视频需有视频绑定。主站支持 OpenAI/Grok 图片、Gemini 图片及使用 Grok 兼容协议的视频；具体模型、尺寸和参考图数量仍须匹配现有媒体规则与上游能力。价格沿用现有分组，不在这里单独定价。
3. 预览当前草稿，确认顺序后打开总开关并保存。具体规格优先，同级取第一条，不跨规则搜索。预览不创建绑定、不生成、不扣费，实际还要看用户权限、余额和账号可用性。关闭总开关阻止新生成，已有授权仍可查询旧任务。保存遇到版本冲突请刷新查看最新配置。

## 客户端工具与重试

- 用户可在「MCP 中心 → 创作设置」分别添加图片和视频分组，起名并设为默认。切换到跟随平台不会删除个人设置。调用记录仅展示最近 50 次创作，费用未返回时显示破折号。
- `media_list_groups`：用户点名分组时先查询个人分组，按别名传入 `group`，例如“用精品画图画一棵树”。不得传入内部编号；别名或规格不可用时不切换。未点名时省略该字段，依次使用明确指定模型的个人默认、图片或视频默认、平台规则。个人备用只在用户开启后按顺序尝试同模型同规格的分组。
- `media_generate_image`、`media_generate_video`：必填 `prompt` 与每次意图唯一的 `operation_id`（建议 UUID）。省略模型和规格时优先用分组支持的管理员默认值；图片支持 `size`、`count`，视频支持 `resolution`、`duration_seconds`。可传 `aspect_ratio`、`references`。
- `media_prepare_upload` 返回 `upload_url`、`asset_id`、过期时间。用户登录后上传一次 PNG/JPEG/WebP，30 分钟内可引用；也可直接引用本授权作品的图片 `asset_id`，支持跨组。最多 4 张，每张 10 MiB、4000 万像素，总计 20 MiB，不接收外部链接或本地路径。
- `media_get_task` 按 `operation_id` 或 `task_id` 查询实时进度。按 `poll_after_seconds` 等待。结算后返回文件 `download_url` 和素材编号，`actual_cost` 取已记录的实际费用，缺失不表示免费。`media_list_tasks` 给出本授权最近的任务和上次查询状态；`media_list_models` 列出可用模型，均非必调步骤。
- 主站按用户和平台分组自动复用或创建专用内部绑定，不创建平台组、不使用用户普通 Key。只在确定尚未提交时按已配置顺序换组。断线后使用原编号查询；`acceptance_unknown` 表示尚无法确认是否受理，不能换编号再生成。长时间无法找回时联系管理员核对原操作和媒体任务。

本地自动化使用假主站、模拟数据库和临时文件。真实发布验收只允许用户 2 的身份、Key 和任务，真实消费需另行授权。
