#!/usr/bin/env pwsh
# Copyright (c) 2023-2024 Zerops s.r.o. All rights reserved. MIT license.

$ErrorActionPreference = 'Stop'

if ($v) {
  $Version = "v${v}"
}
if ($Args.Length -eq 1) {
  $Version = $Args.Get(0)
}

$ZcliInstall = $env:ZCLI_INSTALL
$BinDir = if ($ZcliInstall) {
  "${ZcliInstall}\bin"
} else {
  "${Home}\.zerops\bin"
}

$ZcliExe = "$BinDir\zcli.exe"
$Target = 'win-x64'

$DownloadPath = if (!$Version) {
  "releases/latest/download/zcli-${Target}.exe"
} else {
  "releases/download/${Version}/zcli-${Target}.exe"
}

if (!(Test-Path $BinDir)) {
  New-Item $BinDir -ItemType Directory | Out-Null
}

# get.zerops.io mirrors the releases under GitHub's paths. GitHub is asked when get has not got the file
# (releases before v1.0.47) or does not answer.
curl.exe --fail --connect-timeout 10 -Lo $ZcliExe "https://get.zerops.io/zcli/${DownloadPath}"
if ($LASTEXITCODE -ne 0) {
  curl.exe --fail -Lo $ZcliExe "https://github.com/zeropsio/zcli/${DownloadPath}"
  if ($LASTEXITCODE -ne 0) {
    throw "zCLI could not be downloaded (${DownloadPath})"
  }
}

$User = [System.EnvironmentVariableTarget]::User
$Path = [System.Environment]::GetEnvironmentVariable('Path', $User)
if (!(";${Path};".ToLower() -like "*;${BinDir};*".ToLower())) {
  [System.Environment]::SetEnvironmentVariable('Path', "${Path};${BinDir}", $User)
  $Env:Path += ";${BinDir}"
}

Write-Output ""
Write-Output "zCLI was installed successfully to ${ZcliExe}"
Write-Output "Run 'zcli --help' to get started"
Write-Output "Stuck? Join our Discord https://discord.com/invite/WDvCZ54"
