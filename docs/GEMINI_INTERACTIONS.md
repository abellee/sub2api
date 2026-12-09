# Gemini 生图 Interactions

`POST /v1beta/interactions` 使用 Google 官方的请求体和 `Api-Revision` 请求头，供已启用媒体服务的 Gemini 分组调用。未传版本头时使用 `2026-05-20`。

```json
{
  "model": "gemini-nano-banana-3",
  "input": [{"type": "text", "text": "Draw a red circle on a white background"}],
  "response_format": {
    "type": "image",
    "mime_type": "image/png",
    "image_size": "1K"
  },
  "store": false
}
```

主站沿用现有分组账号选择，把上游地址和凭据交给媒体服务。媒体服务在该分组原有规则的副本上切换为 `/v1beta/interactions`，不修改已保存规则、不管理或选择账号。

请求体保留所有字段，媒体服务沿用已有模型字段写入方式。`input`、`response_format`、`generation_config`、`previous_interaction_id` 和新增扩展字段不会转换成旧版 `contents` 格式。

媒体服务保存实际生成的图片，以图片文件数量回调主站，主站复用原有图片价格和扣费流程。思考步骤中的图片不计入生成张数；空结果失败、不按一张图结算；重复查询和通知使用原任务结算键，不重复扣费。图片尺寸取 `response_format.image_size`，其次 `generation_config.image_config.image_size`，默认 `1K`；现有分组最高价格档为 `4K`，`8K` 与已有大于 2K 的像素尺寸一样归入该档。

同步请求返回官方 interaction 对象。`stream:true` 的上游事件先由媒体服务完整保存，图片落盘、主站结算成功后，以官方 `interaction.created`、`step.start`、`step.delta`、`step.stop`、`interaction.completed` 事件返回。等待期间沿用媒体服务心跳，不在生成期间向客户端交付未结算图片。

`background:true` 保留传给上游，媒体服务按返回的 interaction ID 查询到终态后照常结算。客户端沿用本站现有媒体任务流程：返回 202 和 `task_id`、`poll_url`，通过 `/v1/images/tasks/{task_id}` 取结果。同步等待超时也沿用该流程，客户端断开不取消已受理的持久任务。此改动只增加创建入口，没有实现 Google 的 interaction 查询、删除、取消资源接口。

`previous_interaction_id` 原样交给所选上游，本次没有新增账号绑定策略；连续编辑仍受上游凭据和状态存储范围约束。

官方依据：

- https://aistudio.google.com/api-reference/interactions-api/create-interaction
- https://ai.google.dev/gemini-api/docs/image-generation
- https://aistudio.google.com/docs/streaming

## 验证记录（2026-12-10）

主站 handler、service、routes、securityaudit、mediahub 测试全部通过；媒体服务全部测试及静态检查通过，两个 Linux 程序构建成功。

临时主站和媒体实例使用用户 2、API Key 1045、分组 97，真实生成一张 1024×1024 PNG。任务 `mtask_f794aa074454f71f04cf5a912b4ddbf5` 最终 `completed`，账号 942，账单 6611663，`image_count=1`、`image_size=1K`，实际扣费 `0.065`。入站和上游路径均为 `/v1beta/interactions`。

该时间段用户 2 的另一次调用扣费 `0.01519356`；合计 `0.08019356`，与余额从 `99464.17640818` 降至 `99464.09621462` 完全一致。该 Key 无额度上限，按原逻辑不累加 `quota_used`。两次查询同一任务均成功，账单仍只有一条，余额没有再次减少。

临时回调配置修正后沿用同一任务完成结算，没有重发生成。验证实例已移除、端口已关闭；临时下载记录按文件删除通知隐藏，计费记录保留。未切换正式站点流量。
