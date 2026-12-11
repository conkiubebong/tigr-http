# Run every test of tigr-http from a clean checkout.
#
#   powershell -NoProfile -ExecutionPolicy Bypass -File tests/run_tests.ps1 [-Daomai PATH] [-Linux]
#
# Interpreter runs: core, golden, fuzz, handler and the legacy probes.
# Native runs (Windows x64 release build): the same programs plus the loopback
# socket pair. -Linux also cross-builds the Linux-safe programs and runs them in
# WSL (Debian) when wsl.exe is available.
param(
    [string]$Daomai = "",
    [switch]$Linux
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
if ($Daomai -eq "") {
    $cmd = Get-Command daomai -ErrorAction SilentlyContinue
    if ($cmd) { $Daomai = $cmd.Source } else { throw "daomai not found: pass -Daomai PATH" }
}
$work = Join-Path ([IO.Path]::GetTempPath()) ("tigr-http-tests-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force $work | Out-Null
$failed = 0

function Run-Step([string]$name, [scriptblock]$body) {
    $global:LASTEXITCODE = 0
    $out = & $body 2>&1 | Out-String
    $code = $LASTEXITCODE
    $last = ($out.Trim() -split "`n" | Select-Object -Last 1).Trim()
    if ($code -ne 0 -and $name -notlike "legacy router*") {
        Write-Host "FAIL  $name (exit $code)"; Write-Host $out; $script:failed++
    } elseif ($name -like "legacy router*" -and $code -ne 42) {
        Write-Host "FAIL  $name (exit $code, expected 42)"; Write-Host $out; $script:failed++
    } else {
        Write-Host "ok    $name  $last"
    }
}

# interpreter
foreach ($t in "core_test", "handler_test", "golden_test", "fuzz_test") {
    Run-Step "run $t" { & $Daomai run --path . "tests/$t.tg" }
}
foreach ($t in "wire_probe", "json_probe") {
    Run-Step "run $t" { & $Daomai run --path . "tests/$t.tg" }
}
Run-Step "legacy router_probe (exit 42 is success)" { & $Daomai run --path . "tests/router_probe.tg" }

# native Windows
foreach ($t in "core_test", "handler_test", "golden_test", "fuzz_test") {
    Run-Step "native $t" { & $Daomai build "tests/$t.tg" --path . --release -o "$work\$t.exe"; & "$work\$t.exe" }
}
foreach ($t in "transport_probe", "client_probe") {
    Run-Step "native $t" { & $Daomai build "tests/$t.tg" --path . --release -o "$work\$t.exe"; & "$work\$t.exe" }
}
foreach ($n in "net_server", "net_server_pull", "net_client") {
    & $Daomai build "tests/$n.tg" --path . --release -o "$work\$n.exe" | Out-Null
}
foreach ($srv in "net_server", "net_server_pull") {
    $port = 18200 + (Get-Random -Maximum 700)
    $p = Start-Process -FilePath "$work\$srv.exe" -ArgumentList "$port", "3" -PassThru -NoNewWindow -RedirectStandardOutput "$work\$srv.txt"
    Start-Sleep -Milliseconds 800
    Run-Step "native loopback $srv" { & "$work\net_client.exe" "$port" }
    if (-not $p.WaitForExit(15000)) { $p.Kill(); Write-Host "FAIL  $srv did not finish"; $failed++ }
}

# Linux via WSL
if ($Linux) {
    $wsl = Get-Command wsl.exe -ErrorAction SilentlyContinue
    if (-not $wsl) { Write-Host "skip  Linux (wsl.exe not found)" } else {
        $lin = Join-Path $work "linux"
        New-Item -ItemType Directory -Force $lin | Out-Null
        foreach ($t in "core_test", "golden_test", "fuzz_test", "net_server_pull", "net_client") {
            & $Daomai build "tests/$t.tg" --path . --release --target linux-x64 -o "$lin\$t" | Out-Null
        }
        $drive = $lin.Substring(0, 1).ToLower()
        $wlin = "/mnt/$drive" + ($lin.Substring(2) -replace "\\", "/")
        $wroot = "/mnt/" + $root.Substring(0, 1).ToLower() + ($root.Substring(2) -replace "\\", "/")
        foreach ($t in "core_test", "golden_test", "fuzz_test") {
            $c = "chmod +x $wlin/*; cd $wroot && $wlin/$t"
            Run-Step "linux $t" { wsl.exe -- bash -c $c }
        }
        $c2 = "cd $wroot; $wlin/net_server_pull 18899 3 > /tmp/tigr_http_srv.txt 2>&1 & sleep 1; $wlin/net_client 18899; r=`$?; wait; exit `$r"
        Run-Step "linux loopback" { wsl.exe -- bash -c $c2 }
    }
}

Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
if ($failed -gt 0) { Write-Host "$failed step(s) failed"; exit 1 }
Write-Host "all steps passed"
