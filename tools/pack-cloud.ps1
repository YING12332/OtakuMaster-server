#Requires -Version 5.1
$ErrorActionPreference = 'Stop'
Set-Location -LiteralPath (Split-Path -Parent $PSScriptRoot)
function Run-Checked([string]$Program, [string[]]$Arguments) {
    & $Program @Arguments
    if ($LASTEXITCODE -ne 0) { throw "$Program failed with exit code $LASTEXITCODE" }
}
function Get-CloudFileDigest([string]$Path) {
    $stream = [IO.File]::OpenRead($Path)
    $algorithm = [Security.Cryptography.SHA256]::Create()
    try {
        return [BitConverter]::ToString($algorithm.ComputeHash($stream)).Replace('-','').ToLowerInvariant()
    } finally {
        $stream.Dispose()
        $algorithm.Dispose()
    }
}

# Build exactly one Linux binary. Never send the repository or production data
# to the Docker build context. Save both images for an offline ECS deployment.
$stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
$base = Join-Path $PWD "dist/cloud-$stamp"
$context = Join-Path $base 'build'
$bundle = Join-Path $base 'package'
New-Item -ItemType Directory -Path $context,$bundle | Out-Null
$original = @{}
foreach ($k in 'GOOS','GOARCH','CGO_ENABLED','GOPROXY') {
    $original[$k] = [Environment]::GetEnvironmentVariable($k)
}
try {
    $env:GOOS='linux'
    $env:GOARCH='amd64'
    $env:CGO_ENABLED='0'
    $env:GOPROXY='off'
    Run-Checked go @('build','-mod=vendor','-buildvcs=false','-trimpath','-ldflags=-s -w','-o',(Join-Path $context 'server'),'./cmd/server')
} finally {
    foreach ($k in $original.Keys) {
        [Environment]::SetEnvironmentVariable($k,$original[$k])
    }
}
$hash = Get-CloudFileDigest (Join-Path $context 'server')
$image = "otakumaster-server-api:cloud-" + $hash.Substring(0,16)
@'
FROM scratch
WORKDIR /app
COPY --chmod=755 server /app/server
EXPOSE 8080
ENTRYPOINT ["/app/server"]
'@ | Set-Content -LiteralPath (Join-Path $context 'Dockerfile') -Encoding ascii
Run-Checked docker @('build','--platform=linux/amd64','-t',$image,$context)
$caddy='caddy:2-alpine'
$arch = if (& docker image ls --quiet $caddy) {
    & docker image inspect $caddy --format '{{.Os}}/{{.Architecture}}'
}
if ($LASTEXITCODE -ne 0 -or $arch -ne 'linux/amd64') {
    Run-Checked docker @('pull','--platform=linux/amd64',$caddy)
}
$proxyID = & docker image inspect $caddy --format '{{.Id}}'
if ($LASTEXITCODE -ne 0) {throw 'Caddy image inspection failed'}
$proxy='otakumaster-caddy:' + $proxyID.Substring(7,16)
Run-Checked docker @('tag',$caddy,$proxy)
Run-Checked docker @('save','-o',(Join-Path $bundle 'images.tar'),$image,$proxy)
$utf8 = New-Object System.Text.UTF8Encoding($false)
foreach ($name in 'deploy.sh','upgrade.sh','compose.cloud.yml','Caddyfile.cloud','tools/check-release.py','tools/check-history.py','internal/cloud/history.json') {
    $source = [IO.File]::ReadAllText((Join-Path $PWD $name))
    [IO.File]::WriteAllText((Join-Path $bundle (Split-Path $name -Leaf)), ($source -replace "\r\n","`n"),$utf8)
}
[IO.File]::WriteAllText((Join-Path $bundle 'images.env'),"OTAKU_IMAGE=$image`nOTAKU_PROXY_IMAGE=$proxy`n",$utf8)
$lines = Get-ChildItem -File $bundle | Sort-Object Name | ForEach-Object {
    (Get-CloudFileDigest $_.FullName) + '  ' + $_.Name
}
[IO.File]::WriteAllText((Join-Path $bundle 'SHA256SUMS'), ($lines -join "`n")+"`n",$utf8)
$out = Join-Path $base 'otaku-cloud.tar.gz'
Run-Checked tar.exe @('-czf',$out,'-C',$bundle,'.')
Write-Host "Ready: $out"
Write-Host "SHA256: $(Get-CloudFileDigest $out)"
