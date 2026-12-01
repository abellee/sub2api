# new-api 上游倍率

账号管理 → 编辑 API Key 账号 → 上游倍率接口选择 `new-api`，填写该上游控制台的用户 ID 和访问令牌。保存后，点击账号列表中的“立即探测上游倍率”。如需持续更新，打开自动探测；如需写入账号倍率，再打开倍率同步。

控制台访问令牌与调用模型的 API Key 是不同凭据。已有访问令牌不会返回前端，编辑时留空保留；更换上游地址、代理或用户 ID 后，需要重新填写访问令牌。切回 Sub2API 会清除该控制台令牌。新建账号可先保存，再编辑配置。

探测只访问配置上游的三个读取接口：

- `GET /api/user/self`：核对用户身份及默认分组。
- `GET /api/token/search`：精确查找当前 API Key，兼容旧版数组和新版分页结果。
- `GET /api/user/self/groups`：读取该用户适用的分组倍率，包含上游用户分组优惠。

接口使用控制台令牌和 `New-Api-User` 请求头，沿用账号代理、请求头配置、地址校验和 TLS 设置，禁止重定向。不调用模型，不修改上游账号。访问令牌需要具备上述接口的读取权限；精确查询 API Key 会将该 Key 作为上游搜索接口的查询参数。

自动分组没有唯一倍率，暂不支持；找不到唯一 Key、身份不符、接口未开放或返回无效倍率时保留原账号倍率，不回退到匿名价格或历史消费记录。上游未配置价格覆盖时读取的是适用分组倍率，不代表每个模型的单价都与本站一致。

已核对的 new-api 接口实现：[用户分组](https://github.com/QuantumNous/new-api/blob/main/controller/group.go)、[令牌查询](https://github.com/QuantumNous/new-api/blob/main/controller/token.go)。
