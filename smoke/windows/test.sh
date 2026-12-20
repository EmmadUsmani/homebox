#!/usr/bin/env bash
set -euo pipefail
if [[ ${SMOKE_WINDOWS:-} != 1 ]]; then
    printf 'SKIP Windows smoke requires SMOKE_WINDOWS=1\n'
    exit 0
fi
vm=${1:?Windows VM name required}
box=${BOX:?box executable required}
if [[ ${SMOKE_WINDOWS_PROFILE:-windows} == windows-11 ]]; then
    # shellcheck disable=SC2016
    "$box" ssh "$vm" -- '$os = Get-CimInstance Win32_OperatingSystem; $release = Get-ItemPropertyValue "HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion" DisplayVersion; if ($os.Caption -notlike "*Windows 11 Pro" -or $release -ne "26H2") { exit 1 }; "$($os.Caption) $release (build $($os.BuildNumber))"'
fi
# PowerShell expands its own variables in the guest.
# shellcheck disable=SC2016
"$box" ssh "$vm" -- '$PSVersionTable.PSVersion.ToString(); if (!(Confirm-SecureBootUEFI) -or !((Get-Tpm).TpmReady)) { exit 1 }; if ((Get-Service sshd).Status -ne "Running") { exit 1 }'
# shellcheck disable=SC2016
"$box" ssh "$vm" -- '$ErrorActionPreference = "Stop"; $ProgressPreference = "SilentlyContinue"; $archive = Join-Path $env:TEMP homebox-mingit.zip; $directory = Join-Path $env:TEMP homebox-mingit; try { Invoke-WebRequest -UseBasicParsing -Uri "https://github.com/git-for-windows/git/releases/download/v2.56.1.windows.1/MinGit-2.56.1-64-bit.zip" -OutFile $archive; if ((Get-FileHash $archive).Hash -ne "4a92850b6e917da4fd010669b614b55dccf5b0ec333a534cc4be4700dfefdafd") { throw "MinGit digest mismatch" }; Expand-Archive $archive $directory; & (Join-Path $directory "cmd/git.exe") --version; exit $LASTEXITCODE } finally { Remove-Item $archive,$directory -Force -Recurse -ErrorAction SilentlyContinue }'
# shellcheck disable=SC2016
"$box" ssh "$vm" -- '$ErrorActionPreference = "Stop"; if ((Get-Service tvnserver).Status -ne "Running") { exit 1 }; $listeners = @(Get-NetTCPConnection -LocalPort 5900 -State Listen); if (!$listeners -or ($listeners | Where-Object { $_.LocalAddress -notin @("127.0.0.1","::1") })) { exit 1 }; "TightVNC listens on guest loopback"'
"$box" doctor "$vm"
