# Builds the Microsoft Store package from the release's Windows zips, on a Windows PC with the Windows SDK:
#   pwsh build.ps1 -Version 1.3.0 -Dist <folder with privatize_<version>_windows_{amd64,arm64}.zip>
# Writes privatize_<version>.msixbundle (upload this to Partner Center; the Store signs it) and, per architecture,
# a stage-<arch> folder that `Add-AppxPackage -Register stage-x64\AppxManifest.xml` installs for testing
# (needs Developer Mode). Identity and Publisher come from Partner Center → Product identity once the name is reserved.
param(
  [Parameter(Mandatory)] [string]$Version,
  [Parameter(Mandatory)] [string]$Dist,
  [string]$Identity = "TheOkayCompany.PrivatizeCLI",
  [string]$Publisher = "CN=The Okay Company",
  [string]$PublisherName = "The Okay Company",
  [string]$Name = "Privatize CLI",
  [string]$Out = "out"
)
$ErrorActionPreference = "Stop"
$makeappx = Get-ChildItem "${env:ProgramFiles(x86)}\Windows Kits\10\bin" -Recurse -Filter makeappx.exe |
  Where-Object FullName -like "*\x64\*" | Sort-Object FullName -Descending | Select-Object -First 1 -ExpandProperty FullName
if (-not $makeappx) { throw "makeappx.exe not found: install the Windows SDK" }
New-Item -ItemType Directory -Force $Out | Out-Null
$Out = (Resolve-Path $Out).Path
$packages = Join-Path $Out "packages"
Remove-Item -Recurse -Force $packages -ErrorAction SilentlyContinue
New-Item -ItemType Directory -Force $packages | Out-Null
$manifest = Get-Content -Raw (Join-Path $PSScriptRoot "AppxManifest.xml")
foreach ($arch in "x64", "arm64") {
  $goarch = @{ x64 = "amd64"; arm64 = "arm64" }[$arch]
  $stage = Join-Path $Out "stage-$arch"
  Remove-Item -Recurse -Force $stage -ErrorAction SilentlyContinue
  New-Item -ItemType Directory -Force $stage | Out-Null
  Expand-Archive -Force (Join-Path $Dist "privatize_${Version}_windows_$goarch.zip") $stage
  Copy-Item -Recurse (Join-Path $PSScriptRoot "Assets") $stage
  $manifest.Replace("{{VERSION}}", "$Version.0").Replace("{{ARCH}}", $arch).Replace("{{IDENTITY}}", $Identity).
    Replace("{{PUBLISHER_NAME}}", $PublisherName).Replace("{{PUBLISHER}}", $Publisher).Replace("{{NAME}}", $Name) |
    Set-Content -Encoding utf8NoBOM (Join-Path $stage "AppxManifest.xml")
  & $makeappx pack /d $stage /p (Join-Path $packages "privatize_${Version}_$arch.msix") /o | Out-Null
  if ($LASTEXITCODE) { throw "makeappx pack failed for $arch" }
}
$bundle = Join-Path $Out "privatize_$Version.msixbundle"
& $makeappx bundle /d $packages /p $bundle /bv "$Version.0" /o | Out-Null
if ($LASTEXITCODE) { throw "makeappx bundle failed" }
Write-Output "made $bundle"
