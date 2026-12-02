# Mirbox（镜匣）

[![License: GPL-3.0](https://img.shields.io/badge/license-GPL--3.0-blue.svg)](LICENSE)
[![Release](https://img.shields.io/github/v/release/qinglong-ql/mirbox)](https://github.com/qinglong-ql/mirbox/releases)
[![Platform](https://img.shields.io/badge/platform-Windows%2010%20%7C%2011-informational)](#系统要求)
[English](README.en.md)


把压缩包挂成盘符的 Windows 小工具。双击压缩包 → 出现一个盘符 → 里面的文件直接打开；用完卸载，盘符消失，硬盘上不残留解压出来的文件。

> **这是一个个人兴趣项目**，按“现状”提供，不做任何可用性承诺。代码以 GPL-3.0 开源：可自由使用、修改、分发，但衍生作品必须同样以 GPL-3.0 开源；风险自负，重要数据请先备份。

## 下载安装

**最新版**：[Releases 页面](https://github.com/qinglong-ql/mirbox/releases/latest)

直链：[MirboxSetup.exe](https://github.com/qinglong-ql/mirbox/releases/latest/download/MirboxSetup.exe)

1. 双击 `MirboxSetup.exe`
2. UAC 提示点「是」（要装 WinFsp 驱动）
3. 出现 SmartScreen「Windows 已保护你的电脑」时点「更多信息 → 仍要运行」（安装包未做代码签名）
4. 装完即可双击或右键 zip / 7z 压缩包挂载
## 便携版（免安装）

[下载便携版 zip](https://github.com/qinglong-ql/mirbox/releases/download/v0.1.0-20261202/Mirbox-Portable-0.1.0-20261202.zip)：解压到任意目录，双击 `Mirbox.exe`。

- 首次运行会提示「镜匣还没有关联到本机」，点「是」即注册右键菜单（挂载为盘符 / 解压 / 压缩）与文件格式关联——**只写 HKCU，不需要管理员**
- 挂载前先右键目录里的 `winfsp.msi` →「安装」（需要管理员）
- 撤销关联：`Mirbox.exe --unregister`
- 已经装过安装版的话，便携版不会冲突，注册会指向最后运行的那个版本
## 截图

![主界面](assets/screenshots/main-ui.png)

![挂载后的盘符](assets/screenshots/mount-drive.png)

![右键菜单：解压 / 挂载为盘符](assets/screenshots/context-menu.png)
## 能做什么

- **挂载**：把 `zip / 7z / mb / tar / tar.gz / gz / bz2 / xz / wim / iso / rar / cab` 等归档挂成一个只读盘符，用资源管理器或任何程序直接访问
- **浏览**：不挂载也能双击打开压缩包，看里面的文件
- **压缩**：右键「压缩成 .mb」，自带两种引擎（ZPAQ 压得更狠，LZMA2 更快）
- **解压**：右键「解压到…」，不用先开主界面
- **右键集成**：安装时注册文件关联与右键菜单，卸载时还原

## 系统要求

- Windows 10 / 11，x64
- 挂载功能依赖 [WinFsp](https://winfsp.dev)（安装器会随包静默安装；源码构建时需要自己准备，见下）

## 从源码构建

```bash
# 1. 准备 Go 1.22+
# 2. 把第三方二进制放进 vendor/（见 scripts/fetch-assets.ps1 的说明）
powershell -ExecutionPolicy Bypass -File scripts/fetch-assets.ps1

# 3. 构建主程序 + 安装器
bash build.sh
# 产物：build/Mirbox.exe、build/MirboxSetup.exe
```

`vendor/` 需要这些文件（都是第三方，不进仓库）：

| 文件 | 来源 | 说明 |
|---|---|---|
| `7z.dll` | 7-Zip 官方 extra 包 | 归档引擎 |
| `7z.exe` | 同上 | 控制台版，构建时会改名为 `Mirbox7z.exe` |
| `zpaq.exe` | [zpaq](http://mattmahoney.net/dc/zpaq.html) | `.mb` 的 ZPAQ 引擎（v7.15） |
| `winfsp.msi` | [WinFsp releases](https://github.com/winfsp/winfsp/releases) | 挂载运行时（2.1.25156） |

校验和与许可证信息见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

## 目录结构

```
src/             Go 源码（主程序 + 安装器）
  setup/         安装器：把 payload 内嵌进 exe，装 WinFsp、写关联、建快捷方式
shell-ext/      经典右键菜单扩展（C++）
assets/         图标
tests/          验收脚本（Python，调 exe 做真挂载并比对哈希）
docs/           设计说明与变更记录
installer/      免编译的 PowerShell 安装/卸载脚本
scripts/        构建辅助
```

## 已知边界

- **VHD / VHDX 没有“挂载”**：它们是磁盘镜像，需要管理员调用系统 `Mount-DiskImage`；请用资源管理器右键「装载」
- **ISO / WIM 可以挂载**，但走的是 7-Zip 只读解析（界面显示「7z引擎」），不是 Windows 原生镜像装载；不支持引导/启动语义
- RAR 只读：unRAR 许可证不允许创建 RAR 压缩包
- 加密压缩包目前直接报错，不会崩
- 7z/rar 的随机读是“按文件按需提取”，第一次打开大文件需要等提取完成

## 许可

- 本项目自有代码：[GPL-3.0](LICENSE)
- 第三方组件：[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)

如果你要分发自己构建的安装包，请把 `THIRD_PARTY_NOTICES.md` 里列出的许可证文本一并附上。
