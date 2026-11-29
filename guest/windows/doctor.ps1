$ErrorActionPreference = 'Stop'
$failure = $false
function Report([string]$name, [bool]$ok) {
    if ($ok) { "PASS $name" } else { "FAIL $name"; $script:failure = $true }
}

try {
    Resolve-DnsName example.com -Type A | Out-Null
    $response = Invoke-WebRequest -Uri $env:HOMEBOX_PUBLIC_URL -UseBasicParsing -TimeoutSec 15
    Report 'gateway-egress' ($response.StatusCode -eq 200)
} catch { Report 'gateway-egress' $false }

$index = 0
foreach ($target in ($env:HOMEBOX_DENY_TARGETS -split ' ')) {
    if (!$target) { continue }
    $index++
    $hostName, $port = $target -split ':', 2
    $client = [System.Net.Sockets.TcpClient]::new()
    try {
        $connected = $false
        try { $connected = $client.ConnectAsync($hostName, [int]$port).Wait(1500) -and $client.Connected } catch [AggregateException] {}
        Report "deny-host-canary-$index" (!$connected)
    } finally { $client.Dispose() }
}
$routes = @(Get-NetRoute -AddressFamily IPv4 -DestinationPrefix '0.0.0.0/0')
Report 'gateway-only-default-route' ($routes.Count -eq 1 -and $routes[0].NextHop -eq $env:HOMEBOX_GATEWAY_IP)
$privateCanary = [System.Net.Sockets.TcpClient]::new()
try {
    $connected = $false
    try { $connected = $privateCanary.ConnectAsync($env:HOMEBOX_GATEWAY_IP,443).Wait(1500) -and $privateCanary.Connected } catch [AggregateException] {}
    Report 'deny-private-gateway-tcp' (!$connected)
} finally { $privateCanary.Dispose() }
if ($failure) { exit 1 }
