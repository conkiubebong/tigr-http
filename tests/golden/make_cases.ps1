# Convert cases.src to cases.tsv: name<TAB>kind<TAB>hex of the exact input bytes.
param([string]$Dir = $PSScriptRoot)
$out = New-Object System.Collections.Generic.List[string]
foreach ($line in Get-Content (Join-Path $Dir 'cases.src')) {
    if ($line -eq '' -or $line.StartsWith('#')) { continue }
    $p = $line.Split('|', 3)
    $text = $p[2]
    $text = [regex]::Replace($text, '\{rep:(\d+):(.*?)\}', { param($m) $r = $m.Groups[2].Value; ($r * [int]$m.Groups[1].Value) })
    $bytes = New-Object System.Collections.Generic.List[byte]
    $i = 0
    while ($i -lt $text.Length) {
        $c = $text[$i]
        if ($c -eq '\' -and $i + 1 -lt $text.Length) {
            $n = $text[$i + 1]
            if ($n -eq 'r') { $bytes.Add(13); $i += 2; continue }
            if ($n -eq 'n') { $bytes.Add(10); $i += 2; continue }
            if ($n -eq 't') { $bytes.Add(9); $i += 2; continue }
            if ($n -eq '0') { $bytes.Add(0); $i += 2; continue }
            if ($n -eq 'x') { $bytes.Add([Convert]::ToByte($text.Substring($i + 2, 2), 16)); $i += 4; continue }
        }
        $bytes.Add([byte][char]$c); $i++
    }
    $hex = -join ($bytes | ForEach-Object { $_.ToString('x2') })
    $out.Add($p[0] + "`t" + $p[1] + "`t" + $hex)
}
[System.IO.File]::WriteAllText((Join-Path $Dir 'cases.tsv'), (($out -join "`n") + "`n"))
"$($out.Count) cases"
