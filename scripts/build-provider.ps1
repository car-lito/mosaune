param([string]$Go='go',[Parameter(Mandatory=$true)][string]$Key,[ValidateSet('tmdb','musicbrainz')][string]$Provider='tmdb',[Parameter(Mandatory=$true)][string]$Version,[switch]$NewSigningKey)
$ErrorActionPreference='Stop'
$goCommand=(Get-Command $Go).Source
$projectRoot=Split-Path -Parent $PSScriptRoot
$keyFile=[IO.Path]::GetFullPath($Key)
$previousDirectory=Get-Location
$previousOS=$env:GOOS
$previousArch=$env:GOARCH
$previousCGO=$env:CGO_ENABLED
try {
 Set-Location -LiteralPath (Join-Path $projectRoot 'extension-kit')
 $env:CGO_ENABLED='0'
 $env:GOOS='wasip1';$env:GOARCH='wasm'
 $code="providers/$Provider/provider.wasm"
 & $goCommand build -trimpath "-ldflags=-s -w -X main.buildVersion=$Version" -o $code "./providers/$Provider/source"
 if($LASTEXITCODE -ne 0){throw 'Compilation du fournisseur impossible.'}
 $env:GOOS=$previousOS;$env:GOARCH=$previousArch
 $packages=Join-Path $projectRoot 'resources/packages'
 [IO.Directory]::CreateDirectory($packages) | Out-Null
 $arguments=@('run','./cmd/package-provider','-provider',$Provider,'-key',$keyFile,'-public',(Join-Path $projectRoot 'resources/provider-package-key.pub'),'-version',$Version,'-code',$code,'-out',(Join-Path $packages "$Provider-$Version.mosaune.zip"))
 if($NewSigningKey){$arguments+='-create-key'}
 & $goCommand @arguments
 if($LASTEXITCODE -ne 0){throw 'Signature du fournisseur impossible.'}
} finally {
 $env:GOOS=$previousOS;$env:GOARCH=$previousArch;$env:CGO_ENABLED=$previousCGO
 Set-Location -LiteralPath $previousDirectory
}
