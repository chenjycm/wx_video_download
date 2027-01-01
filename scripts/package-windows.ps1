param(
    [string]$Architecture = "amd64",
    [string]$WailsBin = "wails"
)

$ErrorActionPreference = "Stop"
$RootDir = Split-Path -Parent $PSScriptRoot
$Version = if ($env:APP_VERSION) { $env:APP_VERSION } else { git -C $RootDir describe --tags --always --dirty }
$DistDir = Join-Path $RootDir "dist"
$Source = Join-Path $RootDir "build\bin\wx_video_download.exe"
$Output = Join-Path $DistDir "wx_video_download_$($Version)_windows_$($Architecture).exe"

if (-not (Get-Command $WailsBin -ErrorAction SilentlyContinue)) {
    throw "未找到 wails 命令，请先执行：go install github.com/wailsapp/wails/v2/cmd/wails@v2.11.0"
}

New-Item -ItemType Directory -Force -Path $DistDir | Out-Null
Push-Location $RootDir
try {
    Write-Host "正在构建 windows/$Architecture 桌面应用..."
    & $WailsBin build -platform "windows/$Architecture"
    if ($LASTEXITCODE -ne 0) {
        throw "Wails 构建失败"
    }
    if (-not (Test-Path $Source)) {
        throw "Wails 构建产物不存在：$Source"
    }
    Copy-Item $Source $Output -Force
}
finally {
    Pop-Location
}

Write-Host "打包完成：$Output"
