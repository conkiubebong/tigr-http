# Interop test of the tigr-http server with the Go net/http client as the oracle.
#
#   powershell -NoProfile -ExecutionPolicy Bypass -File tests/interop/run_interop.ps1 [-Daomai PATH] [-Net PATH] [-Fs PATH] [-Win32 PATH] [-Mime PATH] [-Big 100000000] [-Linux] [-NoWindows]
#
# Builds tests/net_srv.tg (strict, release) for Windows and, with -Linux, for linux-x64 (run in WSL Debian),
# builds the Go client for both, and runs it. The client starts the server itself with several
# configurations, checks 100 MB transfers in both directions and the server's peak memory.
param(
    [string]$Daomai = "",
    [string]$Net = "",
    [string]$Fs = "",
    [string]$Win32 = "",
    [string]$Mime = "",
    [int64]$Big = 100000000,
    [switch]$Linux,
    [switch]$NoWindows
)
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
$parent = Split-Path -Parent $root
if ($Daomai -eq "") { $c = Get-Command daomai -ErrorAction SilentlyContinue; if ($c) { $Daomai = $c.Source } else { throw "daomai not found: pass -Daomai" } }
if ($Net -eq "") { $Net = Join-Path $parent "tigr-net" }
if ($Fs -eq "") { $Fs = Join-Path $parent "tigr-fs" }
if ($Win32 -eq "") { $Win32 = Join-Path $parent "tigr-win32" }
if ($Mime -eq "") { $Mime = Join-Path $parent "tigr-mime" }
$work = Join-Path ([IO.Path]::GetTempPath()) ("tigr-http-interop-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force $work | Out-Null
Set-Location $root
$failed = 0

function Build-Client([string]$goos, [string]$out) {
    Push-Location (Join-Path $root "tests/interop/client")
    $env:GOOS = $goos; $env:GOARCH = "amd64"; $env:CGO_ENABLED = "0"
    & go build -o $out .
    $code = $LASTEXITCODE
    Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED -ErrorAction SilentlyContinue
    Pop-Location
    if ($code -ne 0) { throw "go build failed" }
}

if (-not $NoWindows) {
    Write-Host "== windows-x64"
    & $Daomai build --strict --release --path . --path $Net --path $Fs --path $Win32 --path $Mime tests/net_srv.tg -o "$work\net_srv.exe"
    if ($LASTEXITCODE -ne 0) { throw "server build failed (strict)" }
    & $Daomai build --strict --release --path . --path $Net tests/net_cli.tg -o "$work\net_cli.exe"
    if ($LASTEXITCODE -ne 0) { throw "client build failed (strict)" }
    Build-Client "windows" "$work\client.exe"
    & "$work\client.exe" -server "$work\net_srv.exe" -client "$work\net_cli.exe" -dir "$work\run-win" -big $Big
    if ($LASTEXITCODE -ne 0) { $failed++ }
}
if ($Linux) {
    Write-Host "== linux-x64 (WSL)"
    $lin = Join-Path $work "linux"
    New-Item -ItemType Directory -Force $lin | Out-Null
    $src = [IO.File]::ReadAllText((Join-Path $root "tests/net_srv.tg")).Replace("static_windows", "static_linux").Replace("tigrfs_windows", "tigrfs_linux")
    [IO.File]::WriteAllText("$lin\net_srv.tg", $src, (New-Object Text.UTF8Encoding($false)))
    [IO.File]::WriteAllText("$lin\tigr_net_sys.tg", "from tigr_net.linux.sys import *`n", (New-Object Text.UTF8Encoding($false)))
    & $Daomai build --strict --release --target linux-x64 --path $lin --path $root --path $Net --path $Fs --path $Mime "$lin\net_srv.tg" -o "$lin\net_srv"
    if ($LASTEXITCODE -ne 0) { throw "linux server build failed" }
    $csrc = [IO.File]::ReadAllText((Join-Path $root "tests/net_cli.tg"))
    [IO.File]::WriteAllText("$lin\net_cli.tg", $csrc, (New-Object Text.UTF8Encoding($false)))
    & $Daomai build --strict --release --target linux-x64 --path $lin --path $root --path $Net "$lin\net_cli.tg" -o "$lin\net_cli"
    if ($LASTEXITCODE -ne 0) { throw "linux client build failed" }
    Build-Client "linux" "$lin\client"
    $w = "/mnt/" + $lin.Substring(0, 1).ToLower() + $lin.Substring(2).Replace("\", "/")
    wsl.exe -- bash -c "chmod +x $w/net_srv $w/net_cli $w/client; rm -rf /tmp/tigr_http_interop; $w/client -server $w/net_srv -client $w/net_cli -dir /tmp/tigr_http_interop -big $Big"
    if ($LASTEXITCODE -ne 0) { $failed++ }
}
Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
if ($failed -gt 0) { Write-Host "interop: FAILED"; exit 1 }
Write-Host "interop: all checks passed"