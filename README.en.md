# Mirbox

Mount archives as drive letters on Windows — double-click a zip/7z/iso, get a read-only drive, work with the files inside without extracting them. Unmount and the drive and cache disappear.

> A personal hobby project, provided as-is. Licensed **GPL-3.0**: free to use, modify and distribute, but derivative works must also be GPL-3.0.

[中文说明](README.md)

## Download

**Latest release**: https://github.com/qinglong-ql/mirbox/releases/latest

Direct: [MirboxSetup.exe](https://github.com/qinglong-ql/mirbox/releases/latest/download/MirboxSetup.exe)

1. Run `MirboxSetup.exe`
2. Accept UAC (it installs the WinFsp driver)
3. If SmartScreen warns, choose "More info → Run anyway" (the installer is not code-signed)
4. Double-click or right-click a zip/7z/iso to mount

## Screenshots

![Main window](assets/screenshots/main-ui.png)

![Mounted drive](assets/screenshots/mount-drive.png)

![Context menu](assets/screenshots/context-menu.png)

## Features

- **Mount**: zip / 7z / mb / tar / tar.gz / gz / bz2 / xz / wim / iso / rar / cab as a read-only drive letter
- **Browse**: open an archive without mounting
- **Compress**: right-click "Compress to .mb" (ZPAQ or LZMA2)
- **Extract**: right-click "Extract to…"
- **Shell integration**: file associations and context menu registered at install, restored at uninstall

## Supported formats

| Format | Mount | Engine |
|---|---|---|
| zip, 7z, rar, cab, iso, wim, .001 | ✅ | 7-Zip on-demand extraction |
| mb | ✅ | ZPAQ |
| tar, tar.gz, tgz, gz, bz2, xz | ✅ | native Go |
| VHD / VHDX | ❌ | disk images — use Explorer "Mount" (admin) |

ISO/WIM are mounted as archives through 7-Zip read-only parsing, not as native Windows disk images; boot semantics are not supported.

## Requirements

- Windows 10 / 11, x64
- [WinFsp](https://winfsp.dev) for mounting (bundled and installed silently by the setup)

## Build from source

```bash
# 1. Go 1.22+
# 2. fetch third-party binaries (verified SHA256, not in repo)
powershell -ExecutionPolicy Bypass -File scripts/fetch-assets.ps1

# 3. build app + installer
bash build.sh
# outputs: build/Mirbox.exe, build/MirboxSetup.exe
```

## License

- Own code: [GPL-3.0](LICENSE)
- Third-party components and their licenses: [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)
