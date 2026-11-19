# 获取构建所需的第三方二进制，放进 vendor/。
#
# 用法：
#   powershell -ExecutionPolicy Bypass -File scripts/fetch-assets.ps1
#   powershell -ExecutionPolicy Bypass -File scripts/fetch-assets.ps1 -SevenZipRoot "C:\Program Files\7-Zip"
#
# 说明：
#   · WinFsp 的 MSI 自带直链，脚本会自动下载并校验 SHA256
#   · 7-Zip 与 zpaq 需要你本机已有（或手动下载），脚本只负责拷贝、改名、校验
#   · 所有文件都会按 THIRD_PARTY_NOTICES.md 里的期望哈希做比对，不匹配会提示

param(
    [string]$VendorDir = (Join-Path (Split-Path -Parent $PSScriptRoot) "vendor"),
    [string]$SevenZipRoot = "C:\Program Files\7-Zip",
    [string]$ZpaqPath = ""
)

$ErrorActionPreference = "Stop"
New-Item -ItemType Directory -Force -Path $VendorDir | Out-Null

$expected = @{
    "7z.dll"       = "03eb5595e6778b7a9734a4424f87b74e87b9ca26bf878cfd92245c9cc3cbe4ad"
    "Mirbox7z.exe" = "f21514bf23f8f083a182cd96e13fa32ec3114a174461fedfa9ad6863dc06a95a"
    "MirboxZpaq.exe" = "3b6a31e7f30262494c19e2b582f93bd9e2bd2790901ad6173d148dceb97762af"
    "winfsp.msi"   = "073a70e00f77423e34bed98b86e600def93393ba5822204fac57a29324db9f7a"
}

function Check-Hash([string]$file) {
    $name = Split-Path -Leaf $file
    if (-not $expected.ContainsKey($name)) { return }
    $h = (Get-FileHash $file -Algorithm SHA256).Hash.ToLower()
    if ($h -ne $expected[$name]) {
        Write-Host "[!] $name 哈希不匹配" -ForegroundColor Yellow
        Write-Host "    期望 $($expected[$name])" -ForegroundColor DarkGray
        Write-Host "    实际 $h" -ForegroundColor DarkGray
    } else {
        Write-Host "[ok] $name 哈希校验通过" -ForegroundColor Green
    }
}

# ── 1. WinFsp MSI ───────────────────────────────────────────────────────────
$msi = Join-Path $VendorDir "winfsp.msi"
if (-not (Test-Path $msi)) {
    $url = "https://github.com/winfsp/winfsp/releases/download/v2.1/winfsp-2.1.25156.msi"
    Write-Host "下载 WinFsp: $url"
    try {
        Invoke-WebRequest -Uri $url -OutFile $msi -UseBasicParsing
    } catch {
        Write-Host "[!] 下载失败：$_" -ForegroundColor Yellow
        Write-Host "    请手动下载后放到 $msi" -ForegroundColor Yellow
    }
}
if (Test-Path $msi) { Check-Hash $msi }

# ── 2. 7-Zip：从本机安装目录拷贝 ────────────────────────────────────────────
$dll = Join-Path $VendorDir "7z.dll"
$exe = Join-Path $VendorDir "Mirbox7z.exe"
if (-not (Test-Path $dll)) {
    $src = Join-Path $SevenZipRoot "7z.dll"
    if (Test-Path $src) {
        Copy-Item $src $dll
        Write-Host "[ok] 已从 $SevenZipRoot 复制 7z.dll"
    } else {
        Write-Host "[!] 没找到 7z.dll" -ForegroundColor Yellow
        Write-Host "    装一个 7-Zip（https://www.7-zip.org/），或用 -SevenZipRoot 指定目录" -ForegroundColor Yellow
    }
}
if (-not (Test-Path $exe)) {
    $src = Join-Path $SevenZipRoot "7z.exe"
    if (Test-Path $src) {
        Copy-Item $src $exe
        Write-Host "[ok] 已复制 7z.exe → Mirbox7z.exe"
    } else {
        Write-Host "[!] 没找到 7z.exe" -ForegroundColor Yellow
    }
}
foreach ($f in @($dll, $exe)) { if (Test-Path $f) { Check-Hash $f } }

# ── 3. zpaq ────────────────────────────────────────────────────────────────
$zp = Join-Path $VendorDir "MirboxZpaq.exe"
if (-not (Test-Path $zp)) {
    if ($ZpaqPath -and (Test-Path $ZpaqPath)) {
        Copy-Item $ZpaqPath $zp
        Write-Host "[ok] 已复制 zpaq → MirboxZpaq.exe"
    } else {
        Write-Host "[!] 缺少 zpaq.exe（.mb 的 ZPAQ 引擎）" -ForegroundColor Yellow
        Write-Host "    下载：http://mattmahoney.net/dc/zpaq.html（v7.15），或 -ZpaqPath 指定" -ForegroundColor Yellow
    }
}
if (Test-Path $zp) { Check-Hash $zp }

Write-Host ""
Write-Host "vendor/ 内容："
Get-ChildItem $VendorDir -File | Select-Object Name, @{n = 'MB'; e = { [math]::Round($_.Length / 1MB, 2) } } | Format-Table -AutoSize
