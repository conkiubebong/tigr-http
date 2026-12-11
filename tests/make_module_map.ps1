# Regenerates the "Public API" list of MODULE_MAP.md from the sources: powershell -File tests/make_module_map.ps1
$root = Split-Path -Parent $PSScriptRoot
$bt = [string][char]96
$dash = [string][char]0x2014
$lines = New-Object Collections.Generic.List[string]
foreach ($f in Get-ChildItem (Join-Path $root "tigr_http") -Filter *.tg | Sort-Object Name) {
    $rel = "tigr_http/" + $f.Name
    $class = ""
    foreach ($l in [IO.File]::ReadAllLines($f.FullName)) {
        if ($l -match '^class ([A-Za-z][A-Za-z0-9_]*)') { $class = $Matches[1]; $lines.Add("- $bt$rel$bt $dash class $bt$class$bt"); continue }
        if ($l -match '^def ([A-Za-z][A-Za-z0-9_]*\(.*\)( -> [^:]+)?):\s*$') { $class = ""; $lines.Add("- $bt$rel$bt $dash $bt$($Matches[1])$bt"); continue }
        if ($l -match '^    def ([A-Za-z][A-Za-z0-9_]*\(.*\)( -> [^:]+)?):\s*$' -and $class -ne "" -and -not $class.StartsWith("_")) {
            $sig = $Matches[1]
            $lines.Add("- $bt$rel$bt $dash $bt$class.$sig$bt")
        }
    }
}
$out = (Join-Path $root "tests/module_map_api.txt")
[IO.File]::WriteAllLines($out, $lines, (New-Object Text.UTF8Encoding($false)))
Write-Host "$($lines.Count) entries in $out"