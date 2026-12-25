param(
    [ValidatePattern('^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$')]
    [string]$Version = '2.8.10',
    [string]$Go = 'go'
)

$ErrorActionPreference = 'Stop'
$PortableRoot = Split-Path -Parent $PSScriptRoot
$PortableDist = Join-Path $PortableRoot 'dist'
$PortableName = 'Codex-Usage-Portable-x64.exe'
$PortableOutput = Join-Path $PortableDist $PortableName
$PortableOldOS = $env:GOOS
$PortableOldArch = $env:GOARCH
$PortableOldCGO = $env:CGO_ENABLED
New-Item -ItemType Directory -Path $PortableDist -Force | Out-Null

Push-Location -LiteralPath $PortableRoot
try {
    $PortableCommit = 'source'
    if (Test-Path -LiteralPath '.git') {
        $PortableCommit = git rev-parse --short HEAD
        if ($LASTEXITCODE -ne 0) { throw 'Cannot resolve build revision' }
    }
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'
    $PortableFlags = "-s -w -H=windowsgui -X github.com/zJay26/codex-usage/internal/app.Version=$Version -X github.com/zJay26/codex-usage/internal/app.Commit=$PortableCommit"
    & $Go build -mod=readonly -trimpath -buildvcs=false -ldflags $PortableFlags -o $PortableOutput ./cmd/codex-usage-portable
    if ($LASTEXITCODE -ne 0) { throw 'Windows portable build failed' }

    $PortableHash = (Get-FileHash -Algorithm SHA256 -LiteralPath $PortableOutput).Hash.ToLowerInvariant()
    $PortableSums = Join-Path $PortableDist 'SHA256SUMS'
    [IO.File]::WriteAllText($PortableSums, "$PortableHash  $PortableName`n")
    $DownloadBase = "https://github.com/508liang/codex-usage-portable/releases/download/v$Version"
    $Manifest = [ordered]@{
        tag_name = "v$Version"
        assets = @(
            [ordered]@{
                name = $PortableName
                browser_download_url = "$DownloadBase/$PortableName"
                size = (Get-Item -LiteralPath $PortableOutput).Length
                digest = "sha256:$PortableHash"
            }
            [ordered]@{
                name = 'SHA256SUMS'
                browser_download_url = "$DownloadBase/SHA256SUMS"
                size = (Get-Item -LiteralPath $PortableSums).Length
            }
        )
    }
    [IO.File]::WriteAllText((Join-Path $PortableDist 'update.json'), ($Manifest | ConvertTo-Json -Depth 4))
} finally {
    Pop-Location
    $env:GOOS = $PortableOldOS
    $env:GOARCH = $PortableOldArch
    $env:CGO_ENABLED = $PortableOldCGO
}
