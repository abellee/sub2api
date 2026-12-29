# 独立 IPv6 地址池

适用于同一台 Linux 主机上的多个 host 网络网关。服务器需安装 iproute2，并已配置公网 IPv6 和默认路由。

1. 从 backend 目录运行 `CGO_ENABLED=0 go build -o sub2api-ipv6d ./cmd/ipv6d`，将程序安装到 `/usr/local/libexec/sub2api-ipv6d`。将本目录的两个 systemd 文件放到 `/etc/systemd/system/`。按网关运行用户调整 SocketUser。
2. 在 `/etc/sub2api-ipv6d.conf` 中分两行设置 `DEVICE=网卡名` 和 `CIDR=运营商分配的网段`。运行 `systemctl daemon-reload` 和 `systemctl enable --now sub2api-ipv6d.socket`。服务在首次连接时启动。
3. 将宿主机 `/run/sub2api-ipv6d` 只读挂载到各网关的同名目录，设置 `SUB2API_IPV6_SOCKET=/run/sub2api-ipv6d/manager.sock`。保留网关原有权限。未设置该变量时沿用单实例内置地址池。
4. 先确认没有旧网关仍在独立管理地址。如果原来已启用内置池，先停用策略并等在用地址自然释放，再切换。不要同时启用两套管理方式。
5. 后台「IPv6 出口」填写相同网段，网卡可留空。先验证新地址公网连通性，再为需要的账号选择策略。未选择策略的账号不使用地址池。

网关每 15 秒同步策略和账号编号。服务独占 /var/lib/sub2api-ipv6d/pool.json，连接存续期间保留地址引用。服务不可用时依赖地址池的新请求会报错，不会改用其他出口。用 `journalctl -u sub2api-ipv6d` 查看日志。变更允许的网段前应先停用策略并等待旧地址释放完毕，保留状态文件。
