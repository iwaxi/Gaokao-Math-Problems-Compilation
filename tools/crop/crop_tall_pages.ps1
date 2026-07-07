#!/usr/bin/env pwsh
# Post-process: split tall-page PDF into per-page crops with margins
# Usage: pwsh tools/crop_tall_pages.ps1 -Input <pdf> -Output <pdf> [-Margin 57]
param(
    [Parameter(Mandatory=$true)] [string]$Input,
    [Parameter(Mandatory=$true)] [string]$Output,
    [int]$Margin = 57  # ~2cm in bp
)

$ErrorActionPreference = "Stop"
$tempDir = Join-Path ([System.IO.Path]::GetTempPath()) "gaokao_crop_$(Get-Random)"
New-Item -ItemType Directory -Force $tempDir | Out-Null

try {
    $pageCount = (pdfinfo $Input | Select-String "Pages:" | ForEach-Object { $_ -replace '.*:\s+', '' } | ForEach-Object { [int]$_ })
    Write-Host "Input: $pageCount pages"

    # Split
    rungs -q -dNOPAUSE -dBATCH -sDEVICE=pdfwrite -sOutputFile="$tempDir\page_%d.pdf" $Input 2>&1 | Out-Null

    # Crop each page
    $cropped = @()
    for ($i = 1; $i -le $pageCount; $i++) {
        $inPage = "$tempDir\page_$i.pdf"
        $outPage = "$tempDir\page_${i}_crop.pdf"
        if (Test-Path $inPage) {
            pdfcrop --margins "$Margin $Margin $Margin $Margin" $inPage $outPage 2>&1 | Out-Null
            $cropped += $outPage
        }
    }

    # Merge
    rungs -q -dNOPAUSE -dBATCH -sDEVICE=pdfwrite -sOutputFile=$Output $cropped 2>&1 | Out-Null
    Write-Host "Output: $Output"

    # Report page sizes
    rungs -q -dNOPAUSE -dBATCH -sDEVICE=bbox $Output 2>&1 | ForEach-Object {
        if ($_ -match '%%BoundingBox:\s+(\S+)\s+(\S+)\s+(\S+)\s+(\S+)') {
            $w = [float]$Matches[3] - [float]$Matches[1]
            $h = [float]$Matches[4] - [float]$Matches[2]
            Write-Host ("  {0:F0} x {1:F0} pt = {2:F1} x {3:F1} cm" -f $w, $h, ($w*0.03528), ($h*0.03528))
        }
    }
} finally {
    Remove-Item -Recurse -Force $tempDir -ErrorAction SilentlyContinue
}
