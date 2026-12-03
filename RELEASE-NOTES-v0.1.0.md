# Mirbox v0.1.0-20261202

把压缩包挂成盘符的 Windows 小工具 —— 双击 zip / 7z / ISO，出现一个只读盘符，里面的文件直接打开；右键卸载，盘符消失，缓存清理。

> 个人兴趣项目，免费，**GPL-3.0** 开源，按现状提供。
> 本版修复了安装包解压失败 / “装完还是旧版”的两个构建问题。

## 下载

| 文件 | 大小 | SHA256 |
|---|---|---|
| `MirboxSetup.exe` | 6,882,304 B | `57b1c64f07ece3396128dbcdef7471398ae53033e91fc893dc1b8a1c65a4664f` |

安装器内置 WinFsp v2.1.25156，安装时静默装好，无需单独下载。

## 安装

1. 双击 `MirboxSetup.exe`
2. 若出现 UAC 提示，点「是」（需要装 WinFsp 驱动、写入 Program Files）
3. 若出现 SmartScreen「Windows 已保护你的电脑」，点「更多信息 → 仍要运行」（安装包未做代码签名）
4. 完成后双击任意支持的压缩包即可挂载

## 使用

- 挂载：双击压缩包，或右键选择「挂载为盘符」，从 F: 往后分配一个只读盘
- 卸载：`Mirbox.exe -U` 全部卸载，或在资源管理器右键该盘符选择「卸载」
- 盘符里的文件有真实路径，常规软件可以直接打开（只读，保存请另存到本地）
- 不预先解压整包；7z / rar / cab / ISO 按需提取到临时缓存，卸载后清理

## 支持格式

- 压缩包：zip、7z、rar、cab、.001 分卷
- 归档：tar、tar.gz、tgz、gz、bz2、xz
- 镜像归档：iso、wim（按归档只读解析，不是系统原生装载）
- 自有格式：mb（ZPAQ / LZMA2）

## 边界说明

- 仅支持挂载浏览，不支持压缩包内写入
- **VHD / VHDX 不支持**：磁盘镜像请用资源管理器右键「装载」（需要管理员）
- 加密压缩包目前不支持，会直接报错
- ISO / WIM 可以挂载浏览，但不处理引导、启动语义
- RAR 只读：unRAR 许可证不允许创建 RAR
- 系统要求：Windows 10 / 11 x64（WinFsp 依赖）

## 本版修复

- 安装器内嵌的解压器 `extractor.exe` 缺少 `7z.dll`，会报「解压组件失败: exit status 2」；现在把 `7z.dll` 一起内嵌并写入临时目录
- `payload.7z` 多包了一层 `payload\` 目录，安装器解压后只看到目录、逐文件复制被跳过，表现为“安装成功但仍是旧版”；改为在 payload 目录内打包，条目回到根级

## 截图

![挂载管理器](https://raw.githubusercontent.com/qinglong-ql/mirbox/main/assets/screenshots/main-ui.png)

![资源管理器里的盘符](https://raw.githubusercontent.com/qinglong-ql/mirbox/main/assets/screenshots/mount-drive.png)

## 第三方组件

7-Zip（LGPL + unRAR 限制）、zpaq（public domain）、WinFsp（GPLv3 + FLOSS 例外）、cgofuse（MIT）。详见仓库 `THIRD_PARTY_NOTICES.md`。

## 源码构建

```powershell
# 1. 拉取第三方二进制（带 SHA256 校验，不进仓库）
scripts/fetch-assets.ps1
# 2. 构建（Go 1.22+）
bash build.sh
```
