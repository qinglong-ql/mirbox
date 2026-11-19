# 第三方组件与许可证

本项目自有代码以 MIT 发布（见 [LICENSE](LICENSE)）。下面这些组件不属于本项目，各自按自己的许可证分发。

> **如果你要分发构建好的安装包**，请把对应组件的许可证文本一并附上（文件里给出了获取地址）。只发源码仓库时，这些二进制不在仓库里，由使用者自行获取。

## 1. 7-Zip（归档引擎）

| 项 | 值 |
|---|---|
| 版本 | 26.02（x64 控制台版）/ 7z.dll 同源 |
| 上游 | https://www.7-zip.org/ |
| 作者 | Igor Pavlov |
| 许可证 | GNU LGPL v2.1+，另含 unRAR 限制条款 |
| 本仓库用法 | `vendor/7z.dll`、`vendor/7z.exe`（构建时改名为 `Mirbox7z.exe`），通过独立文件调用，不静态链接 |
| 期望 SHA256 | `7z.dll` `03eb5595e6778b7a9734a4424f87b74e87b9ca26bf878cfd92245c9cc3cbe4ad`<br>`Mirbox7z.exe` `f21514bf23f8f083a182cd96e13fa32ec3114a174461fedfa9ad6863dc06a95a` |

义务要点：

- 附 LGPL 文本（https://www.gnu.org/licenses/old-licenses/lgpl-2.1.txt）
- 保留版权声明（二进制内已有）
- 提供获取源码的途径（7-Zip 官网）
- unRAR 限制：不得用其中的 unRAR 代码开发 RAR 压缩器。本项目只读 RAR，不创建 RAR。

## 2. zpaq

| 项 | 值 |
|---|---|
| 版本 | 7.15 |
| 上游 | http://mattmahoney.net/dc/zpaq.html |
| 作者 | Matt Mahoney |
| 许可证 | Public Domain |
| 本仓库用法 | `vendor/zpaq.exe`（构建时改名为 `MirboxZpaq.exe`），子进程调用 |
| 期望 SHA256 | `3b6a31e7f30262494c19e2b582f93bd9e2bd2790901ad6173d148dceb97762af` |

Public Domain，无强制义务；保留出处是礼貌做法。

## 3. WinFsp（挂载运行时）

| 项 | 值 |
|---|---|
| 版本 | 2.1.25156 |
| 上游 | https://github.com/winfsp/winfsp/releases/tag/v2.1 |
| 作者 | Bill Zissimopoulos / Navimatics LLC |
| 许可证 | GPLv3 + FLOSS 例外 |
| 本仓库用法 | `vendor/winfsp.msi`，安装时由 `msiexec /qn` 静默安装；运行期以驱动 + DLL 形式被本程序调用 |
| 期望 SHA256 | `073a70e00f77423e34bed98b86e600def93393ba5822204fac57a29324db9f7a` |

义务要点（只在**分发二进制**时触发）：

- 附 GPLv3 全文（https://www.gnu.org/licenses/gpl-3.0.txt）
- 指明源码获取方式：上面的 GitHub 仓库，标签 `v2.1`
- 说明未做修改（本项目原样分发官方 MSI）

**FLOSS 例外**的作用是允许非 GPL 程序调用 WinFsp 的接口；它不会豁免“分发 WinFsp 二进制时要附许可证并提供源码”这一条。

## 4. cgofuse

| 项 | 值 |
|---|---|
| 模块 | `github.com/winfsp/cgofuse v1.6.0` |
| 许可证 | MIT |
| 作者 | John Carroll |
| 仓库 | https://github.com/winfsp/cgofuse |

MIT 要求在发行物中保留版权声明。文本与 [LICENSE](LICENSE) 中的 MIT 条款相同，版权人为上表作者。

## 5. Go 运行时

编译产物内含 Go 运行时（BSD 3-Clause，Copyright The Go Authors，https://go.dev/LICENSE）。
分发二进制时建议在 NOTICE 中保留该声明。

## 6. 构建期工具（不随产品分发）

- `upx`：GPLv2+，仅用于本地体积实验，未随产品发布
- `verpatch`：仅本地写版本资源，未随产品发布

## 本项目声明

- 本项目没有包含任何 WinMount 的代码或二进制
- 本项目不包含 RAR 压缩实现（RAR 为 win.rar GmbH 的商标，本项目只做只读解压）
- 图标为本项目自制
