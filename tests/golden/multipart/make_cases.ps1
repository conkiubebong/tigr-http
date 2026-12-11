# Turns cases.src into cases.tsv (id, boundary, body as hex). Usage: make_cases.ps1
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$out = New-Object Collections.Generic.List[string]
foreach ($line in [IO.File]::ReadAllLines((Join-Path $here "cases.src"))) {
    if ($line.StartsWith("#") -or $line.Trim() -eq "") { continue }
    $p = $line.Split("`t")
    $id = $p[0]; $boundary = $p[1]; $text = ""
    if ($p.Length -gt 2) { $text = $p[2] }
    $bytes = New-Object Collections.Generic.List[byte]
    $i = 0
    while ($i -lt $text.Length) {
        $c = $text[$i]
        if ($c -eq '\' -and $i + 1 -lt $text.Length) {
            $n = $text[$i + 1]
            if ($n -eq 'r') { $bytes.Add(13); $i += 2 }
            elseif ($n -eq 'n') { $bytes.Add(10); $i += 2 }
            elseif ($n -eq 't') { $bytes.Add(9); $i += 2 }
            elseif ($n -eq '\') { $bytes.Add(92); $i += 2 }
            elseif ($n -eq 'x') { $bytes.Add([Convert]::ToByte($text.Substring($i + 2, 2), 16)); $i += 4 }
            else { throw "bad escape in $id" }
        } else {
            foreach ($b in [Text.Encoding]::UTF8.GetBytes([string]$c)) { $bytes.Add($b) }
            $i += 1
        }
    }
    $hex = -join ($bytes | ForEach-Object { $_.ToString("x2") })
    $out.Add("$id`t$boundary`t$hex")
}
[IO.File]::WriteAllLines((Join-Path $here "cases.tsv"), $out, (New-Object Text.UTF8Encoding($false)))
(Get-Content (Join-Path $here "cases.tsv")) -join "`n" | Out-Null
Write-Host "cases: $($out.Count)"