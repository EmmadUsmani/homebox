$ErrorActionPreference = 'Stop'
$gateway = Get-NetAdapter | Where-Object MacAddress -eq '@@GATEWAY_MAC@@'
$ingress = Get-NetAdapter | Where-Object MacAddress -eq '@@INGRESS_MAC@@'
if (@($gateway).Count -ne 1 -or @($ingress).Count -ne 1) { throw 'Expected both network adapters' }
Set-NetIPInterface -InterfaceIndex $ingress.ifIndex -AddressFamily IPv4 -Dhcp Disabled
Get-NetIPAddress -InterfaceIndex $ingress.ifIndex -AddressFamily IPv4 -ErrorAction SilentlyContinue | Remove-NetIPAddress -Confirm:$false -ErrorAction SilentlyContinue
Get-NetRoute -InterfaceIndex $ingress.ifIndex -AddressFamily IPv4 -DestinationPrefix '0.0.0.0/0' -ErrorAction SilentlyContinue | Remove-NetRoute -Confirm:$false
New-NetIPAddress -InterfaceIndex $ingress.ifIndex -IPAddress '@@INGRESS_ADDRESS@@' -PrefixLength 24 | Out-Null
Set-NetIPInterface -InterfaceIndex $gateway.ifIndex -AddressFamily IPv4 -Dhcp Disabled
Get-NetIPAddress -InterfaceIndex $gateway.ifIndex -AddressFamily IPv4 -ErrorAction SilentlyContinue | Remove-NetIPAddress -Confirm:$false -ErrorAction SilentlyContinue
Get-NetRoute -InterfaceIndex $gateway.ifIndex -AddressFamily IPv4 -DestinationPrefix '0.0.0.0/0' -ErrorAction SilentlyContinue | Remove-NetRoute -Confirm:$false
New-NetIPAddress -InterfaceIndex $gateway.ifIndex -IPAddress '@@GUEST_ADDRESS@@' -PrefixLength 24 -DefaultGateway '@@GATEWAY_ADDRESS@@' | Out-Null
Set-DnsClientServerAddress -InterfaceIndex $gateway.ifIndex -ServerAddresses @(@@DNS@@)

# Install Microsoft's pinned Win32-OpenSSH package when the OS lacks sshd.
$sshd = Get-Service sshd -ErrorAction SilentlyContinue
if (!$sshd) {
    New-NetFirewallRule -Name Homebox-SSH-Setup -DisplayName Homebox-SSH-Setup -Direction Inbound -Action Block -Protocol TCP -LocalPort 22 | Out-Null
    $installer = Join-Path $env:TEMP 'homebox-openssh.msi'
    try {
        $ProgressPreference = 'SilentlyContinue'
        Invoke-WebRequest -UseBasicParsing -TimeoutSec 90 -OutFile $installer -Uri 'https://github.com/PowerShell/Win32-OpenSSH/releases/download/10.4.0.0p1-Preview/OpenSSH-Win64-v10.4.0.0.msi'
        if ((Get-FileHash $installer).Hash -ne '788d8643464a01eb63640a2fd746f9ed23d106b5a901a35f88dc8cd40e446ac9') { throw 'OpenSSH MSI digest mismatch' }
        if ((Get-AuthenticodeSignature $installer).Status -ne 'Valid') { throw 'OpenSSH MSI signature validation failed' }
        $options = @('/i', ('"{0}"' -f $installer), '/quiet', '/norestart', 'ADDLOCAL=Server')
        $result = Start-Process msiexec.exe -ArgumentList $options -Wait -PassThru
        if ($result.ExitCode -ne 0) { throw "OpenSSH install returned $($result.ExitCode)" }
    } finally {
        Remove-Item -LiteralPath $installer -Force -ErrorAction SilentlyContinue
    }
    $sshd = Get-Service sshd
}
if ($sshd.Status -eq 'Running') { Stop-Service sshd }
Set-Service sshd -StartupType Manual
$sshRoot = Join-Path $env:ProgramData 'ssh'
New-Item -ItemType Directory $sshRoot -Force | Out-Null
Copy-Item (Join-Path $PSScriptRoot 'ssh_host_ed25519_key') (Join-Path $sshRoot 'ssh_host_ed25519_key') -Force
$privateKey = Join-Path $sshRoot 'ssh_host_ed25519_key'
$owner = [Security.Principal.SecurityIdentifier]::new('S-1-5-32-544')
$system = [Security.Principal.SecurityIdentifier]::new('S-1-5-18')
$acl = [Security.AccessControl.FileSecurity]::new()
$acl.SetOwner($owner)
$acl.SetAccessRuleProtection($true, $false)
foreach ($identity in @($owner, $system)) {
    $rule = [Security.AccessControl.FileSystemAccessRule]::new($identity, 'FullControl', 'Allow')
    $acl.AddAccessRule($rule)
}
Set-Acl -LiteralPath $privateKey -AclObject $acl -ErrorAction Stop
$keyFile = Join-Path $sshRoot 'administrators_authorized_keys'
Copy-Item (Join-Path $PSScriptRoot 'client.pub') $keyFile -Force
& icacls.exe $keyFile /inheritance:r /grant:r '*S-1-5-32-544:F' '*S-1-5-18:F' | Out-Null
if ($LASTEXITCODE -ne 0) { throw 'authorized_keys ACL setup failed' }
@'
ListenAddress @@INGRESS_ADDRESS@@
HostKey __PROGRAMDATA__/ssh/ssh_host_ed25519_key
PubkeyAuthentication yes
PasswordAuthentication no
AllowUsers homebox
AuthorizedKeysFile __PROGRAMDATA__/ssh/administrators_authorized_keys
'@ | Set-Content (Join-Path $sshRoot 'sshd_config') -Encoding ascii
New-ItemProperty -Path 'HKLM:\SOFTWARE\OpenSSH' -Name DefaultShell -Value "$env:SystemRoot\System32\WindowsPowerShell\v1.0\powershell.exe" -PropertyType String -Force | Out-Null
Get-NetFirewallRule -Name OpenSSH-Server-In-TCP -ErrorAction SilentlyContinue | Disable-NetFirewallRule
New-NetFirewallRule -Name Homebox-SSH -DisplayName Homebox-SSH -Direction Inbound -Action Allow -Protocol TCP -LocalPort 22 -InterfaceAlias $ingress.Name -LocalAddress '@@INGRESS_ADDRESS@@' | Out-Null

Get-NetFirewallRule -Name Homebox-SSH-Setup -ErrorAction SilentlyContinue | Remove-NetFirewallRule

$serviceBoot = Join-Path $sshRoot 'homebox-start-sshd.ps1'
@'
$ErrorActionPreference = 'Stop'
for ($i = 0; $i -lt 180; $i++) {
    $address = Get-NetIPAddress -IPAddress '@@INGRESS_ADDRESS@@' -AddressState Preferred -ErrorAction SilentlyContinue
    if ($address) {
        try {
            Start-Service sshd -ErrorAction Stop
            if ((Get-Service sshd).Status -eq 'Running') { exit 0 }
        } catch {}
    }
    Start-Sleep -Seconds 1
}
exit 1
'@ | Set-Content $serviceBoot -Encoding ascii
$taskParams = '-NoProfile -NonInteractive -ExecutionPolicy Bypass -File "' + $serviceBoot + '"'
$action = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument $taskParams
Register-ScheduledTask -TaskName HomeboxOpenSSH -Trigger (New-ScheduledTaskTrigger -AtStartup) -Action $action -User SYSTEM -RunLevel Highest -Force | Out-Null
Set-Service sshd -StartupType Manual -ErrorAction Stop
Start-Service sshd -ErrorAction Stop
for ($attempt = 0; $attempt -lt 15; $attempt++) {
    if ((Get-Service sshd).Status -eq 'Running' -and (Get-NetTCPConnection -State Listen -LocalAddress '@@INGRESS_ADDRESS@@' -LocalPort 22 -ErrorAction SilentlyContinue)) { break }
    Start-Sleep -Seconds 1
}
if ($attempt -eq 15) { throw 'OpenSSH service did not open its private listener' }
$desktop = Join-Path $PSScriptRoot 'desktop.ps1'
if (Test-Path -LiteralPath $desktop) {
    # SSH remains available for repair if TightVNC cannot be downloaded.
    & powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File $desktop
}
$ready = 'C:\ProgramData\Lima'
New-Item -ItemType Directory -Path $ready -Force | Out-Null
New-Item -ItemType File -Path (Join-Path $ready 'lima-boot-done.txt') -Force | Out-Null
