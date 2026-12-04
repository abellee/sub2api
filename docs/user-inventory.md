# 用户道具

用户点击侧栏或余额卡片的“道具”，打开自己的道具列表。列表按道具汇总数量，显示对应素材、名称、简介及当前一件的剩余抵扣额度。每页 20 种道具；停用的已拥有道具仍显示，标明已停用。

用户管理的“更多 → 道具管理”打开目标用户的同一列表，并提供赠送和删除功能。赠送从 status=active 的道具中选择，数量为 1～1000000 的整数；确认后赠送。删除也可选数量，数量不足时整次拒绝，不自动削减。

管理员每次修改都有独立请求编号；重试原请求不会重复赠送或删除。后台再次核验管理员权限、目标用户存在性、道具状态与数量，将库存变更和操作记录一起提交。操作记录保存管理员、目标用户、道具、操作、数量和结果数量，位于 lotteryd 的 inventory_admin_changes 表。

删除抵扣道具优先扣除未开始使用的数量，保留当前一件已使用后的剩余额度。全部删除时清除未用额度；已经预留并进入系统结算的抵扣保留，避免跨服务出现退款状态不一致。

接口由 lotteryd 提供：

- GET /v1/me/items：仅当前登录用户的库存，不能用查询参数指定其他用户。
- GET /v1/admin/users/{userID}/items：管理员查看指定用户。
- POST /v1/admin/users/{userID}/items：管理员修改；固定字段 request_id、item_id、quantity、operation（grant/delete）。
- GET /v1/admin/points/items?status=active：管理员获取可赠送的道具。

SDK 同步固定到 audit-sdk 分支的 419094d0ef1bf98109a9ac48983aa1b6d5e015cb，包含 sdk-2026.12.04.3 标签及后续合并。依赖版本和源码摘要一起更新。主站沿用兼容的 CaptureRequest / ObserveUpstream 接口，新版源头过滤与重试隔离直接生效；本轮没有另建最终记录采集器。当前 latest 的 Responses 转发已在采集启动后重新读取请求 Context。

发布仍需准备与新 SDK 完整提交对应的私有构建包，再按既有流程构建主站；SDK 源码不进入公开主站仓库。道具接口需要部署新版 lotteryd 才可在线使用。

## 本地验证（2026-12-04）

道具服务的 store/server/app 测试在隔离 PostgreSQL 14 中通过，包含并发赠送去重、删除数量、停用道具、分页、权限、抵扣额度保存及待结算抵扣保留。前端相关测试共 47 项通过，类型检查和 ESLint 通过。Linux 主站采集兼容测试通过 race 检查。

SDK 的 Linux 全量 race 检查仅 TestPostgreSQLShutdownReleasesQueuedGroups 失败；该测试轮询 writeCommands 通道长度，而消费者可能已将全部命令移入待提交分组，导致误报“writers did not enter grouping”。在旧固定版本 cc9c231c5195 的独立源码中也复现相同失败（10 次中 4 次），相关测试和分组实现没有变化。其余包通过。本次保留上游源码原样，不能把 SDK 全量结果写成全通过。

Windows 上的兼容测试遇到旧 SQLite 文件 URI 不支持盘符的问题；正式兼容验证使用 Linux 和隔离 PostgreSQL。未在生产赠送、删除道具或重启服务。
