# 分组 Temperature 兼容

后台「分组管理」的新建和编辑窗口中，Anthropic 分组可配置独立的「Temperature 兼容」开关及替换值。默认关闭，推荐值为 `1`，允许范围 `0–1`。

开启后，请求中已有的数字 `temperature` 会在模型校验前替换；没有该字段时保持模型默认值。适用于 Messages、count_tokens、Chat Completions 和 Responses 入口，支持账号模型映射及 API Key 透传。

Sonnet 5.5 的 `does not support non-default temperature` 应通过设置替换值 `1` 处理。其他值仍受模型限制；此开关不会跳过思考参数、top_p、top_k 等其他校验，也独立于「旧版思考参数转换」。

管理 API 字段：

```json
{"anthropic_temperature_compat":{"enabled":true,"temperature":1}}
```

更新分组时省略整个字段会保留原配置；设 `enabled:false` 关闭兼容。分组复制保留配置，更换为非 Anthropic 平台时清空。发布需应用数据库迁移 `289_group_anthropic_temperature_compat.sql`。

2026-12-08 排查：006_CC-Kiro稳定版为分组 14。近 48 小时查询到 1,618 次 Sonnet 5.5 temperature 校验错误，尚未发往上游。本次开发没有修改线上分组配置。
