param([switch]$Silent)
# Mirbox 安装器：注册表由程序自己写（--install），避免 PowerShell 引号/通配符坑
$ErrorActionPreference = "Continue"
$base = $PSScriptRoot
$exe  = Join-Path $base "Mirbox.exe"

if (-not (Test-Path $exe)) {
    Write-Host "[错误] 找不到 Mirbox.exe，请保持脚本与 exe 同目录"
    if (-not $Silent) { Read-Host "按回车退出" }
    exit 1
}

Write-Host "=== Mirbox 安装 ==="
Write-Host "主程序 : $exe"

# 版本校验：解压时若程序在运行，exe 可能被跳过
$vf = Join-Path $base "version.txt"
if (Test-Path $vf) {
    $want = (Get-Content $vf -First 1).Trim()
    $have = (Get-FileHash $exe -Algorithm SHA256 -ErrorAction SilentlyContinue).Hash
    if ($have -and $want -and ($have -ne $want)) {
        Write-Host "[!] 目录里的 Mirbox.exe 不是这个版本（上次安装时程序可能还在运行）。" -ForegroundColor Yellow
        Write-Host "    请先结束任务管理器里的 Mirbox.exe，再重新解压安装包。" -ForegroundColor Yellow
    }
}

# WinFsp 检查
$winfsp = @(
    (Join-Path $env:ProgramFiles "WinFsp\bin\winfsp-x64.dll"),
    (Join-Path ${env:ProgramFiles(x86)} "WinFsp\bin\winfsp-x64.dll")
) | Where-Object { $_ -and (Test-Path $_) } | Select-Object -First 1

if (-not $winfsp) {
    Write-Host "[!] 没有检测到 WinFsp 运行时 —— 挂载功能需要它。" -ForegroundColor Yellow
    Write-Host "    下载: https://winfsp.dev/rel/" -ForegroundColor Yellow
    if (-not $Silent) {
        $ans = Read-Host "现在打开下载页? (y/N)"
        if ($ans -eq "y") { Start-Process "https://winfsp.dev/rel/" }
    }
} else {
    Write-Host "[ok] WinFsp: $winfsp"
}

# 写注册表（程序内部完成，无弹窗）
& $exe --install
if ($LASTEXITCODE -ne 0 -and $null -ne $LASTEXITCODE) {
    Write-Host "[!] 注册表写入返回码 $LASTEXITCODE，请检查是否被安全软件拦截。" -ForegroundColor Yellow
}

Write-Host ""
Write-Host "安装完成。" -ForegroundColor Green
Write-Host "  · 压缩包右键：打开 / 挂载为盘符 / 解压到同名文件夹"
Write-Host "  · 文件或文件夹右键：压缩为 .mb / 添加到压缩包..."
Write-Host "  · 盘符右键：卸载 Mirbox 磁盘（Windows 11 需点“显示更多选项”）"
Write-Host "  · 卸载：双击 Mirbox-uninstall.bat（会还原原来的默认程序）"
Write-Host ""
Write-Host "把 .zip 默认程序设为 Mirbox："
Write-Host "  右键压缩包 → 打开方式 → 储镜/Mirbox → 勾选“始终使用”"
Write-Host "  或运行: $exe --setdefault"

if (-not $Silent) { Read-Host "按回车退出" }
