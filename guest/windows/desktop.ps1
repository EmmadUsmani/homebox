$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$directory = Join-Path $env:ProgramData 'HomeboxDesktop'
$credential = Join-Path $directory 'credential'
function Assert-Loopback {
    (Get-Service tvnserver).WaitForStatus('Running', [TimeSpan]::FromSeconds(15))
    $listen = @(Get-NetTCPConnection -State Listen -LocalPort 5900 -ErrorAction SilentlyContinue)
    if ($listen.Count -eq 0 -or @($listen | Where-Object { $_.LocalAddress -notin @('127.0.0.1', '::1') }).Count) {
        throw 'TightVNC did not bind exclusively to guest loopback'
    }
}

if (Test-Path -LiteralPath $credential) {
    Start-Service tvnserver
    Assert-Loopback
    exit 0
}

$installer = Join-Path $env:TEMP ('homebox-tightvnc-' + [Guid]::NewGuid().ToString('N') + '.msi')
try {
    Invoke-WebRequest -Uri 'https://www.tightvnc.com/download/2.8.91/tightvnc-2.8.91-gpl-setup-64bit.msi' -OutFile $installer -UseBasicParsing
    if ((Get-FileHash $installer).Hash -ne '1e62d0c6a61ea0cbe8427c1ed4a926e84c53b0da85bf97056bd2261a88ac8bf8') { throw 'TightVNC MSI digest mismatch' }
    if ((Get-AuthenticodeSignature $installer).Status -ne 'Valid') { throw 'TightVNC MSI signature validation failed' }

    $adapters = @(Get-NetAdapter -Physical | Select-Object -ExpandProperty Name)
    if ($adapters.Count -ne 2) { throw 'Expected both VM adapters for VNC firewall rules' }
    if (!(Get-NetFirewallRule -Name Homebox-VNC-Block -ErrorAction SilentlyContinue)) {
        New-NetFirewallRule -Name Homebox-VNC-Block -DisplayName Homebox-VNC-Block -Direction Inbound -Action Block -Protocol TCP -LocalPort 5900 -InterfaceAlias $adapters | Out-Null
    }
    New-Item -ItemType Directory -Path $directory -Force | Out-Null
    & icacls.exe $directory /inheritance:r /grant:r '*S-1-5-32-544:(OI)(CI)F' '*S-1-5-18:(OI)(CI)F' | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'TightVNC credential ACL setup failed' }

    $bytes = New-Object byte[] 6
    $rng = [Security.Cryptography.RandomNumberGenerator]::Create()
    try { $rng.GetBytes($bytes) } finally { $rng.Dispose() }
    $password = [Convert]::ToBase64String($bytes)
    $options = @('/i', ('"{0}"' -f $installer), '/quiet', '/norestart', 'ADDLOCAL=Server',
        'SERVER_REGISTER_AS_SERVICE=1', 'SERVER_ADD_FIREWALL_EXCEPTION=0',
        'SET_ALLOWLOOPBACK=1', 'VALUE_OF_ALLOWLOOPBACK=1',
        'SET_LOOPBACKONLY=1', 'VALUE_OF_LOOPBACKONLY=1',
        'SET_ACCEPTHTTPCONNECTIONS=1', 'VALUE_OF_ACCEPTHTTPCONNECTIONS=0',
        'SET_USEVNCAUTHENTICATION=1', 'VALUE_OF_USEVNCAUTHENTICATION=1',
        'SET_PASSWORD=1', "VALUE_OF_PASSWORD=$password")
    $result = Start-Process msiexec.exe -ArgumentList $options -Wait -PassThru
    if ($result.ExitCode -ne 0) { throw "TightVNC install returned $($result.ExitCode)" }
    Assert-Loopback

    Add-Type -AssemblyName System.Security
    $protected = [Security.Cryptography.ProtectedData]::Protect(
        [Text.Encoding]::ASCII.GetBytes($password), $null, 'LocalMachine')
    [IO.File]::WriteAllBytes($credential, $protected)
} catch {
    Stop-Service tvnserver -ErrorAction SilentlyContinue
    throw
} finally {
    Remove-Item $installer -Force -ErrorAction SilentlyContinue
}
