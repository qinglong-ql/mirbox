<div align="center">
  <a href="https://github.com/qinglong-ql/mirbox/releases/latest">
    <img src="assets/hero.png" alt="Mirbox — mount archives as drive letters on Windows" width="100%">
  </a>

  <p><strong>Double-click an archive → get a read-only drive letter → open the files inside directly.</strong><br>
  No full extraction, no duplicate copy of the whole archive. Unmount and the drive plus its cache are gone.</p>

  <p>
    <a href="https://github.com/qinglong-ql/mirbox/releases/latest/download/MirboxSetup.exe"><img src="https://img.shields.io/badge/Download-Windows%20installer-2ea44f?style=for-the-badge" alt="Download Windows installer"></a>
    <a href="https://github.com/qinglong-ql/mirbox/releases"><img src="https://img.shields.io/badge/Portable-ZIP-5b9dff?style=for-the-badge" alt="Download portable ZIP"></a>
  </p>

  <p>
    <img src="https://img.shields.io/badge/Windows-10%20%7C%2011%20x64-0078D4?style=flat-square" alt="Windows 10/11 x64">
    <img src="https://img.shields.io/badge/installer-7.4%20MB-7ee0c0?style=flat-square" alt="7.4 MB installer">
    <a href="LICENSE"><img src="https://img.shields.io/badge/license-GPL--3.0-blue?style=flat-square" alt="GPL-3.0"></a>
  </p>

  <p><a href="README.md">中文说明</a> · <a href="https://qinglong-ql.github.io/mirbox/">Website</a> · <a href="https://github.com/qinglong-ql/mirbox/issues">Issues</a></p>
</div>

<p align="center">
  <a href="assets/demo.mp4">
    <img src="assets/demo.gif" alt="10-second demo: mount a ZIP, then browse its photos directly in Explorer" width="100%">
  </a><br>
  <sub>10-second real-world demo (2× speed): right-click and mount a ZIP → a new drive appears → open the photos inside. Click for MP4.</sub>
</p>

---

> **Latest v0.1.4 (2026-12-05)**: encrypted archives, memory/cache fixes, faster launching from mounted `.mb`, more reliable auto-update.
> Full notes: [Release v0.1.4](https://github.com/qinglong-ql/mirbox/releases/tag/v0.1.4) · history: [CHANGELOG](docs/CHANGELOG.md).

## What it does

Your drive is almost full, but you only need a few files from a 60 GB archive.

The usual workflow is: extract → wait → use another 60 GB → delete afterwards. Mirbox mounts the archive as a **read-only drive letter** instead. Browse it in Explorer, copy what you need, then unmount.

- **No full extraction first** — ZIP/TAR are read natively as streams; 7z/RAR/ISO are extracted on demand
- **No long-term duplicate copy** — cache is cleaned up when you unmount
- **Works with any app** — files inside have real drive-letter paths, so Photoshop, Premiere, Office and players can open them directly
- **Your archive is never modified** — read-only mount, no writes

> It is not a replacement for 7-Zip/WinRAR, and not a virtual drive tool. It does one thing: **make an archive behave like a drive.**

## Quick start

1. Run `MirboxSetup.exe` (bundles the WinFsp driver)
2. Double-click an archive, or right-click → **Mount as drive**
3. Use the new drive in Explorer; right-click the drive → **Unmount** when done

The installer is not code-signed, so SmartScreen may warn you. Choose **More info → Run anyway**. You can also use the portable build or compile it yourself.

## Screenshots

![Mount manager](assets/screenshots/main-ui.png)

![The mounted drive in Explorer](assets/screenshots/mount-drive.png)

## Compared with extracting

| | Mirbox | Extract to disk | 7-Zip / WinRAR preview |
|---|---|---|---|
| Extra disk usage | No full extraction | Roughly the extracted size | None |
| Open with other apps | ✅ Real drive path | ✅ | ❌ Usually only inside its own window |
| Modifies the archive | ❌ Read-only | ❌ | ❌ |
| Cleanup | Unmount clears cache | Delete manually | Automatic |
| Best for | Large archives, temporary use | Long-term use, editing | A quick look, one or two files |

## Supported formats

| Type | Formats | Engine |
|---|---|---|
| Archives | `zip` / `7z` / `rar` / `cab` / `.001` volumes | Native ZIP streaming / 7-Zip on demand |
| Tar family | `tar` / `tar.gz` / `tgz` / `gz` / `bz2` / `xz` | Native Go streaming |
| Image archives | `iso` / `wim` | 7-Zip read-only parsing (not native Windows mounting) |
| Native format | `mb` | ZPAQ / LZMA2 |

- **VHD/VHDX are not supported** — use Explorer → **Mount** (requires admin).
- **Encrypted archives are not supported yet** and fail with an explicit error.
- ISO/WIM are mounted for browsing only; boot semantics are not handled.
- RAR is read-only (the unRAR license does not allow creating RAR archives).

## Install

### Installer (recommended)

- Download [`MirboxSetup.exe`](https://github.com/qinglong-ql/mirbox/releases/latest/download/MirboxSetup.exe)
- Run it → accept UAC (installs WinFsp) → done
- File associations and context-menu entries are registered automatically and restored on uninstall

### Portable

- Download `Mirbox-Portable-*.zip` from [Releases](https://github.com/qinglong-ql/mirbox/releases)
- Extract anywhere, install `winfsp.msi` from that folder (admin), then run `Mirbox.exe`
- On first launch it asks whether to register the context menu (writes `HKCU` only, no admin)
- Remove associations with `Mirbox.exe --unregister`

### Requirements

- Windows 10 / 11, x64
- [WinFsp](https://winfsp.dev) for mounting (bundled in the installer)

## FAQ

**Does it modify my archive?**<br>
No. The mount is read-only; delete, rename and write operations are rejected.

**Does it really use no disk space?**<br>
It does not extract the whole archive up front. ZIP/TAR are streamed; 7z/RAR/CAB/ISO extract individual files to a temporary cache on demand, which is cleared when you unmount. Opening one very large file temporarily uses space equal to that file.

**Why is the first open of a big file slow?**<br>
Solid 7z archives and RAR need to locate and extract the target file first. ZIP has a central directory index and is usually fast. It is reading on demand, not hanging.

**Is it safe?**<br>
The code is GPL-3.0 and open source; the app has no network access and no telemetry. The installer is unsigned, hence the SmartScreen warning. You can build it yourself, and SHA256 hashes are published on the Release page.

**How is this different from mounting an ISO?**<br>
Windows "Mount" attaches a disk image device. Mirbox parses archives (including ISO/WIM) as read-only file systems. Use Windows Mount for VHD/VHDX.

**Does it uninstall cleanly?**<br>
Unmounting clears that drive's cache. The installer removes the app, context-menu entries and file associations. WinFsp is a shared component and is not removed automatically; you can uninstall it from Apps if nothing else uses it.

## Build from source

```bash
# 1. Go 1.22+
# 2. Fetch third-party binaries (SHA256-verified, not committed)
powershell -ExecutionPolicy Bypass -File scripts/fetch-assets.ps1

# 3. Build app + installer
bash build.sh
# outputs: build/Mirbox.exe, build/MirboxSetup.exe
```

`vendor/` needs `7z.dll` / `7z.exe` (7-Zip extra package), `zpaq.exe` (v7.15), `winfsp.msi` (2.1.25156). See [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

## License

- Own code: [GPL-3.0](LICENSE)
- Third-party components: [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)

---

<div align="center">
  <p><strong>If Mirbox saves you an extraction or some disk space, a ⭐ Star is the best support.</strong></p>
</div>
