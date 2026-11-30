# Gemini 定时改价（2026-12-01）

已在主站 `15.204.65.44` 设置一次性任务，北京时间 **2026-12-01 10:00:00** 执行。设置时只做只读预演，尚未改价或重启后端。

官方来源：<https://aistudio.google.com/docs/pricing>，2026-12-01 核对 Standard 页签，输出包含思考 token。按用户要求只更新 Standard，Priority 保留现价。

| 每百万 token / 美元 | 输入 | 输出 | 缓存读取 |
| --- | ---: | ---: | ---: |
| Standard | 4 | 20 | 0.20 |

## 执行内容

- 在持久文件 `/app/data/pricing_overrides.json` 中合并 `gemini-4-argon`、`gemini-4-carbon` 的三个 Standard 价格字段，并在已有 `config.yaml` 指定该文件，防止远程价格目录覆盖新价。Priority 字段不写入，继续使用原价。
- 经用户确认，同步更新渠道 26 `gemini-carbon` 的 Carbon 输入、输出及缓存读取价格。与其共用价格条目的 Barium 拆为独立条目并保留原价。
- 通过管理 API 修改渠道价格，保留其他条目及定价字段。渠道 31 已为新价，无需修改。
- 重启后端 `1Panel-sub2api-Sz9h` 加载持久价格配置，可能短暂中断请求。应用自身等待现有 HTTP 请求结束的时间为 5 秒。
- 自动检查 `/health`、两个模型各自的基础名和 low/medium/high 共八个默认价、渠道 26 新价及 Barium 原价，再写入完成记录。

## 服务器文件

- 脚本：`/root/gemini-pricing-20261201/update.py`
- 任务：`/etc/systemd/system/gemini-pricing-20261201.service`
- 定时器：`/etc/systemd/system/gemini-pricing-20261201.timer`
- 执行时备份：`/root/gemini-pricing-20261201/config.yaml.before`、`overrides.before.json`、`channel26.before.json`
- 成功记录：`/root/gemini-pricing-20261201/completed.json`
- 日志：`journalctl -u gemini-pricing-20261201.service`

定时器已启用，`NextElapseUSecRealtime=Tue 2026-12-01 10:00:00 CST`。使用持久的一次性日期定时器，服务器关机错过时间会在恢复后补执行。完成标记避免重复执行。

脚本默认只读预演，只有 `--apply` 才写入，并拒绝在约定时间前写入。备份只创建一次，失败后再次运行不会覆盖原备份。执行失败会留下 systemd 失败状态及日志，不自动掩盖失败或撤回已完成的步骤。

## 集中验证结果

脚本自检通过，覆盖价格合并、配置其他字段保留、重复运行和 Barium 拆分保护。服务器真实配置及管理 API 只读预演通过，渠道拆分后预计 4 条价格。systemd 单元检查通过，定时器已确认 active 且执行时间正确。

未发起付费生成，未读取用户任务。本次完成的是定时任务设置，实际改价结果以 10:00 后的完成记录和日志为准。

如需取消尚未执行的任务：`sudo systemctl disable --now gemini-pricing-20261201.timer`。如果执行后需回退，应使用上述备份恢复配置、覆盖价格和渠道 26 的 `model_pricing`，再重新加载后端。
