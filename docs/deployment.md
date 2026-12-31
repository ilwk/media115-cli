# 播放服务部署

[返回首页](../README.md)

`strm serve` 是唯一需要常驻的组件，只处理签名链接和网盘直链跳转。CLI 的搜索、转存、整理、刮削、同步均按需执行，不需要后台服务或数据库。

## 配置播放凭据

服务端仅需要已配置网盘的认证凭据和稳定的播放签名密钥。同一个服务可同时处理 115 和光鸭。使用系统密钥管理工具，或在服务所在主机创建仅 root 可读（0600）的 `/etc/strm/serve.env` 文件：

```dotenv
STRM_GO_115_COOKIE=替换为你的 App 端 Cookie
# 可选：光鸭认证
# STRM_GO_GUANGYA_CLIENT_ID=
# STRM_GO_GUANGYA_TOKEN=
STRM_GO_PLAY_SECRET=替换为至少32字符的随机密钥
```

在普通 Linux 上可使用 `sudo install -d -m 0700 /etc/strm` 创建目录，使用 `sudoedit /etc/strm/serve.env` 填写凭据，再执行 `sudo chmod 0600 /etc/strm/serve.env`。

生成 STRM 时使用相同的签名密钥。勿将真实凭据写入 Git、Nix 表达式或 Nix store；若令牌更新，重启服务加载最新值。

## 普通 Linux（systemd）

将构建后的二进制安装到 `/usr/local/bin/strm`，再安装随项目提供的 [strm.service](../deploy/systemd/strm.service)：

```sh
sudo install -m 0755 strm /usr/local/bin/strm
sudo install -m 0644 deploy/systemd/strm.service /etc/systemd/system/strm.service
sudo systemctl daemon-reload
sudo systemctl enable --now strm
systemctl status strm
journalctl -u strm -f
```

如需修改监听地址，使用 `sudo systemctl edit strm` 添加 drop-in：

```ini
[Service]
ExecStart=
ExecStart=/usr/local/bin/strm serve --listen 192.168.1.10:8091
```

修改后执行 `sudo systemctl daemon-reload && sudo systemctl restart strm`。

## NixOS

项目提供原生 NixOS module，使用你的系统已有的 nixpkgs 构建，无需额外引入 nixpkgs input。

在已有 flake 的 inputs 中添加：

```nix
strm-go.url = "github:ilwk/strm-go";
```

在目标主机的 modules 列表中加入 `inputs.strm-go.nixosModules.default`，并设置：

```nix
services.strm-go = {
  enable = true;
  listen = "127.0.0.1:8091";
  environmentFile = "/run/secrets/strm-env";
};
```

示例的环境文件可由 sops-nix 等工具生成，不由 Nix store 保存。也可改为前述 root-only 的 `/etc/strm/serve.env`。系统将安装 `strm` CLI 并声明 `strm.service`；使用系统原有的 rebuild 命令应用配置。

## 验证与访问

```sh
curl -f http://127.0.0.1:8091/health
systemctl status strm
```

默认仅监听 loopback。若 Emby/Jellyfin 在另一个容器或主机，需选择它可访问的可信内网地址，或通过已有的内网反代提供入口；STRM 中的 `--base` 应对应该地址。不要裸露到公网。此服务没有视频缓存或转码功能，不需要额外持久化数据目录。

Windows 等无 systemd 的系统直接运行 `strm serve` 即可，由所在系统的服务管理器负责自启。
