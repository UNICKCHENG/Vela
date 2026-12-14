<h1 align="center">
  <img src="../internal/app/assets/vela.svg" width="56" alt="">
  <br>Vela
</h1>

<p align="center">在 Mac 和网盘之间同步文件夹。本地文件照常打开，云端副本可选加密。</p>

<p align="center"><a href="../README.md">English</a> · <strong>简体中文</strong> · <a href="README.zh-Hant.md">繁體中文</a> · <a href="README.ja.md">日本語</a> · <a href="README.ko.md">한국어</a></p>

![Vela 同步概览，显示各文件夹的同步方向、传输进度和近 18 周的同步活动](images/vela-zh-Hans.png)

Vela 采用 [MyGo](https://mygo.run/zh/docs/native-modules) 原生界面，内置 [rclone](https://rclone.org/)。你可以把工作文档设为双向同步，让照片只上传到网盘，再为每个文件夹单独设置同步频率和加密方式。

**开发预览版 · 优先支持 macOS · [MIT 许可证](../LICENSE)**

版本发布后，使用 Apple 芯片的 Mac 可以从 GitHub [Releases](https://github.com/UNICKCHENG/Vela/releases) 下载 DMG 和同名的 `.sha256` 文件。请先在下载目录运行 `shasum -a 256 -c Vela-0.1.1-macOS-arm64.dmg.sha256`，将文件名换成实际名称。预览版仅做了本机临时签名，尚未通过 Apple 公证。

## 不连网盘，先在本机试一次

在 Mac 上准备好 Go 1.27.5 和 Xcode 命令行工具，进入项目根目录运行以下命令。无需另装 rclone。

```sh
make try
```

1. 点「本机测试 ↗」，在访达中打开测试目录。这里的 `Cloud` 用来模拟网盘。
2. 点「添加同步」→「新建同步」，保留默认设置。点「检查变更」，核对后点「确认同步」。在 `Cloud/Demo` 里应该能看到 `Hello.txt`。
3. 在 `Cloud/Demo` 里新建一个文件，再同步一次，看看它是否回到了 `Local`。

每次测试都会创建新的临时目录。要连接真实网盘，请退出测试窗口，运行 `open -n build/Vela.app`。

如果想把 Vela 拖进「应用程序」，运行 `make dmg`，打开 `build/` 下对应本机架构的磁盘映像。

## 连接网盘

首次启动时，选择语言并设置至少 12 个字符的主密码。主密码用于保护这台 Mac 上保存的云存储凭据，可在「设置 → 主密码 → 修改密码」中更改。

点侧栏「云存储」旁的 **+** 添加连接。

| 云存储 | 连接方式 |
| --- | --- |
| Google Drive | 在浏览器中登录，默认连接「我的云端硬盘」。rclone 正在停用共享客户端，建议[创建自己的桌面应用凭据](https://rclone.org/drive/#making-your-own-client-id)。共享云端硬盘可通过已有配置导入。 |
| OneDrive、Dropbox | 在浏览器中完成授权。如果 OneDrive 列出多个云盘，选中要同步的那一个。 |
| Amazon S3、兼容 S3 的存储 | 填写区域和访问密钥。兼容 S3 的服务还需填写 HTTPS 服务地址。添加同步时再指定桶名和子目录，例如 `my-bucket/photos`。 |
| 已配置的 rclone | 点「导入连接」，打开 `rclone.conf`，核对可导入的连接。使用 `crypt` 时，配置里也要有底层网盘连接。Vela 会保存独立副本，原文件保持不变。 |

Google Drive 新连接默认使用「有限访问」（`drive.file`），只能访问同一应用创建或已获授权的文件。如果已有文件夹或其中的文件不可见，可选「完整访问」（`drive`）。此权限允许管理整个云端硬盘，Google 可能会提示应用未经验证。导入已有 rclone 连接会保留原权限。

## 文件现在放在哪里？

按 **⌘N** 添加同步。首次双向同步时，需要有一端为空。

- **在这台 Mac 上**。选「新建同步」，指定本地文件夹和空的云端文件夹。需要加密时，可以只加密文件内容，也可以连同文件名一起加密。
- **已在网盘里**。选「关联已有文件夹」，指定原来的云端文件夹和本地空文件夹。如果之前用 Vela 加密，输入原文件夹密码即可。如果导入的是 `crypt` 连接，直接选它，无需再次加密。

开始前请核对两端路径和变更清单。双向同步遇到同一文件在两端改成不同内容时会暂停。单向同步默认保留目标端独有的文件。开启镜像后，这些文件会在你确认后移入历史目录。

> [!IMPORTANT]
> 主密码用来解锁网盘凭据，文件夹密码用来解密文件。请单独保管文件夹密码并另做备份。同一个云端文件夹一次只让一个客户端写入。

## 日常使用与换机

- Vela 打开并解锁后，默认每 5 分钟检查一次。每个文件夹都能单独设置间隔，最短 1 分钟，也可以手动同步或仅执行一次。
- 按 **⌘K** 搜索上次成功同步时建立的本地文件索引。热力图显示近 18 周每天通过校验的文件变更数。
- 想换回 rclone，可以在「设置」→「rclone」→「导出配置…」中保存加密配置。要包含 Vela 文件夹密钥，先完成首次同步并解锁所有加密文件夹，再勾选对应选项。请把配置保存在同步范围之外。详见[换机与数据恢复](recovery.zh-Hans.md)。

## 平台与开发

目前仅发布适用于 Apple 芯片 Mac 的版本。

构建、测试和提交改动请参阅[贡献指南](../CONTRIBUTING.md)。Vela 采用 [MIT 许可证](../LICENSE)，所用组件保留各自的[第三方许可声明](NOTICE.txt)。
