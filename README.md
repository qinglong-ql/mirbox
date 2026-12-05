<div align="center">
  <a href="https://github.com/qinglong-ql/mirbox/releases/latest">
    <img src="assets/hero.png" alt="Mirbox 镜匣：不用解压，把压缩包挂成盘符" width="100%">
  </a>

  <p><strong>双击压缩包 → 资源管理器多出一个盘符 → 里面的文件直接打开。</strong><br>
  不预先解压整包，不长期占用磁盘；右键卸载，盘符和缓存一起消失。</p>

  <p>
    <a href="https://github.com/qinglong-ql/mirbox/releases/latest/download/MirboxSetup.exe"><img src="https://img.shields.io/badge/下载-Windows%20安装版-2ea44f?style=for-the-badge" alt="下载 Windows 安装版"></a>
    <a href="https://github.com/qinglong-ql/mirbox/releases"><img src="https://img.shields.io/badge/便携版-ZIP-5b9dff?style=for-the-badge" alt="下载便携版"></a>
  </p>

  <p>
    <img src="https://img.shields.io/badge/Windows-10%20%7C%2011%20x64-0078D4?style=flat-square" alt="Windows 10/11 x64">
    <img src="https://img.shields.io/badge/安装包-7.4%20MB-7ee0c0?style=flat-square" alt="安装包 7.4 MB">
    <a href="LICENSE"><img src="https://img.shields.io/badge/license-GPL--3.0-blue?style=flat-square" alt="GPL-3.0"></a>
    <a href="https://github.com/qinglong-ql/mirbox/releases"><img src="https://img.shields.io/github/v/release/qinglong-ql/mirbox?style=flat-square&label=release" alt="release"></a>
  </p>

  <p>
    <a href="README.en.md">English</a> ·
    <a href="https://qinglong-ql.github.io/mirbox/">官网</a> ·
    <a href="https://github.com/qinglong-ql/mirbox/issues">反馈</a>
  </p>
</div>

<p align="center">
  <a href="assets/demo.mp4">
    <img src="assets/demo.gif" alt="10 秒实机演示：右键挂载 ZIP，然后直接浏览盘内照片" width="100%">
  </a><br>
  <sub>10 秒实机演示（2 倍速）：右键挂载 ZIP → 新盘符出现 → 直接打开盘内照片。点击观看 MP4。</sub>
</p>

---

> **最新版本 v0.1.4（2026-12-05）**：加密压缩包支持、内存与缓存修复、`.mb` 盘内启动提速、自动更新更可靠。
> 完整更新说明见 [Release v0.1.4](https://github.com/qinglong-ql/mirbox/releases/tag/v0.1.4)，历史记录见 [CHANGELOG](docs/CHANGELOG.md)。

## 这玩意儿解决什么问题

硬盘红了，但压缩包里只有几个文件现在要用。

正常做法是：解压 → 等半天 → 占掉几十 GB → 用完再删。Mirbox 的做法是：**把压缩包直接挂成一个只读盘符**，用资源管理器进去拿你要的文件，用完右键卸载。

- **不用先解压整包**：zip / tar 原生流式读取，7z / rar / ISO 按需提取
- **不长期占磁盘**：不生成一整份解压副本，卸载后清理缓存
- **常规软件能直接用**：盘符里的文件有真实路径，PS、PR、Office、播放器都能直接打开（只读，保存请另存到本地）
- **原包一根毛都不动**：只读挂载，不会往压缩包里写东西

> 它不是 7-Zip / WinRAR 的替代品，也不是虚拟光驱。它只干一件事：**让压缩包用起来像一个盘。**

## 30 秒上手

1. 下载并运行 `MirboxSetup.exe`（内置 WinFsp 挂载驱动）
2. 双击压缩包，或右键 →「挂载为盘符」
3. 资源管理器里多出一个盘；用完右键盘符 →「卸载」

安装包没有代码签名，首次运行 Windows SmartScreen 可能拦一下：点「更多信息」→「仍要运行」即可。介意的话可以下便携版，或者自己从源码构建。

## 长什么样

![挂载管理器：一个压缩包对应一个盘符](assets/screenshots/main-ui.png)

![资源管理器里就是一个普通的盘，目录和照片直接展开](assets/screenshots/mount-drive.png)

## 和“解压到本地”差在哪

| | Mirbox | 解压到本地 | 7-Zip / WinRAR 窗口预览 |
|---|---|---|---|
| 需要额外磁盘 | 不预先解压整包 | 约等于解压后大小 | 不需要 |
| 能用其他软件打开 | ✅ 有真实盘符路径 | ✅ | ❌ 通常只能在其窗口内看 |
| 会改动原压缩包 | ❌ 只读 | ❌ | ❌ |
| 用完清理 | 卸载盘符即清理缓存 | 手动删 | 自动 |
| 适合 | 大包、临时用、频繁翻 | 长期使用、要修改 | 看一眼、拷一两个文件 |

## 支持格式

| 类型 | 格式 | 引擎 |
|---|---|---|
| 压缩包 | `zip` / `7z` / `rar` / `cab` / `.001` 分卷 | ZIP 原生流式 / 7-Zip 按需提取 |
| 归档 | `tar` / `tar.gz` / `tgz` / `gz` / `bz2` / `xz` | Go 原生流式 |
| 镜像归档 | `iso` / `wim` | 7-Zip 只读解析（不是系统原生装载） |
| 自有格式 | `mb` | ZPAQ / LZMA2 |

- **VHD / VHDX 不支持**：磁盘镜像请用资源管理器右键「装载」（需要管理员）。
- **加密压缩包**：挂载/解压时会弹出密码输入框（zip 走 7-Zip 引擎按需提取，ZipCrypto / AES 都支持）；密码只在内存里，不落盘
- ISO / WIM 可以挂载浏览，但不处理引导、启动语义。
- RAR 只读：unRAR 许可证不允许创建 RAR。

## 安装

### 安装版（推荐）

- 下载 [`MirboxSetup.exe`](https://github.com/qinglong-ql/mirbox/releases/latest/download/MirboxSetup.exe)
- 双击 → UAC 点「是」（要装 WinFsp 驱动）→ 完成
- 自动注册右键菜单和文件关联；卸载时还原

### 便携版（免安装）

- 到 [Releases](https://github.com/qinglong-ql/mirbox/releases) 下载 `Mirbox-Portable-*.zip`
- 解压到任意目录，先安装目录里的 `winfsp.msi`（需要管理员），再运行 `Mirbox.exe`
- 首次运行会问要不要注册右键菜单：只写 `HKCU`，不需要管理员
- 撤销关联：`Mirbox.exe --unregister`

### 系统要求

- Windows 10 / 11，x64
- 挂载依赖 [WinFsp](https://winfsp.dev)（安装版会随包静默安装）

## 常见问题

**会修改我的压缩包吗？**<br>
不会。挂载是只读的，删除、重命名、写入都会被拒绝。

**真的不占磁盘吗？**<br>
不预先解压整个包。`zip` / `tar` 是流式读取；`7z` / `rar` / `cab` / `iso` 在打开具体文件时按需提取到临时缓存，卸载盘符后清理。打开一个很大的文件时，临时缓存会短暂占用对应文件大小的空间。

**为什么第一次打开大文件有点慢？**<br>
7z 固实压缩、RAR 这类格式需要先定位并提取目标文件；zip 有中央目录索引，通常很快。这不是程序卡死，是在按需取数据。

**和虚拟光驱 / 系统「装载」有什么区别？**<br>
系统装载主要针对 ISO / VHD，挂出来的是磁盘设备；Mirbox 把压缩包和 ISO/WIM 当归档解析，挂出来的是只读文件系统。VHD/VHDX 请用系统装载。

**卸载干净吗？**<br>
卸载盘符会清掉该盘的缓存；安装版卸载会移除程序、右键菜单和关联。WinFsp 是共享组件，Mirbox 卸载时不会主动卸载它；确认没有其他软件在用后，可以在应用列表里手动卸载。

**安全吗？**<br>
代码 GPL-3.0 开源，程序没有联网、没有遥测；安装包未签名，所以 SmartScreen 会提示。可以自己构建，Release 页也提供 SHA256。

## 可写覆盖层（v0.1.3，实验性）

挂载盘现在对程序表现为**可写**，但不会修改压缩包本体：

- 新建 / 修改 / 删除 → 全部落到 `%LOCALAPPDATA%\Mirbox\overlay\<压缩包路径哈希>\`
- 读取时先查 overlay，没有再读压缩包
- 压缩包内文件的删除用 `.whiteout` 标记隐藏
- 想恢复原状：直接删掉对应的 overlay 目录

适用：LaunchBox、绿色软件这类“必须往自己目录写配置”的程序。
限制：修改大文件会整体复制到本地；1.8T 级大包首次启动仍要按需解压，会比较慢。
## 检查更新

- **主界面右上角「检查更新」按钮**：点一下立即检查\n- 程序启动 3 秒后也会自动查询 GitHub 最新 Release，发现新版本会弹窗提示
- 可选「自动更新」：下载安装包 → 校验 SHA256 → 静默安装
- 也可选「打开下载页」手动更新
- 手动检查：`Mirbox.exe --check-update`
- 版本号在构建时注入：`VERSION=0.1.2 bash build.sh`
## 从源码构建

```bash
# 1. 准备 Go 1.22+
# 2. 拉取第三方二进制（带 SHA256 校验，不进仓库）
powershell -ExecutionPolicy Bypass -File scripts/fetch-assets.ps1

# 3. 构建主程序 + 安装器
bash build.sh
# 产物：build/Mirbox.exe、build/MirboxSetup.exe
```

`vendor/` 需要：`7z.dll` / `7z.exe`（7-Zip 官方 extra 包）、`zpaq.exe`（v7.15）、`winfsp.msi`（2.1.25156）。校验和与许可证见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

## 许可

- 本项目自有代码：[GPL-3.0](LICENSE)
- 第三方组件：[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)

---

<div align="center">
  <p><strong>如果它帮你省下了一次解压、一块硬盘空间，点个 ⭐ Star 就是最大的支持。</strong></p>
  <p>
    <a href="https://github.com/qinglong-ql/mirbox/stargazers">Star</a> ·
    <a href="https://github.com/qinglong-ql/mirbox/issues">提 Issue</a> ·
    <a href="https://github.com/qinglong-ql/mirbox/fork">Fork</a>
  </p>
</div>
