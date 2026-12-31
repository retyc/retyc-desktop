# check-msi.ps1 MSI: installs the package silently, checks what it put on the
# machine, removes it and checks that nothing is left. For the CI: it removes
# the Retyc already installed for this user, if any, with its login and its data.
param([Parameter(Mandatory)][string]$Msi)
$ErrorActionPreference = 'Stop'

$msiPath = (Resolve-Path $Msi).Path
$exe = Join-Path $env:LOCALAPPDATA 'Programs\Retyc\retyc-desktop.exe'
$shortcut = Join-Path ([Environment]::GetFolderPath('Programs')) 'Retyc.lnk'
$verb = 'HKCU:\Software\Classes\AllFilesystemObjects\shell\Retyc.Send'
$log = Join-Path ([IO.Path]::GetTempPath()) 'retyc-msi.log'

function Invoke-Msi([string]$Action) {
    $p = Start-Process msiexec.exe -ArgumentList "$Action `"$msiPath`" /qn /norestart /l*v `"$log`"" -Wait -PassThru
    if ($p.ExitCode -ne 0) {
        Get-Content $log -Tail 60
        throw "msiexec $Action failed: $($p.ExitCode)"
    }
}

function Assert([bool]$Ok, [string]$What) {
    if (-not $Ok) { throw "failed: $What" }
    Write-Output "ok: $What"
}

Invoke-Msi '/i'
Assert (Test-Path $exe) 'the agent is installed'
Assert (Test-Path $shortcut) 'the Start menu has a shortcut'
Assert ([bool](Get-Item $exe).VersionInfo.ProductVersion) 'the agent has a version'
Assert (-not (Get-Process retyc-desktop -ErrorAction SilentlyContinue)) 'a silent install does not start the agent'

# What the agent registers when it runs, for the uninstaller to remove.
New-Item $verb -Force | Out-Null

# What it keeps for the user: only the settings outlive it.
$data = Join-Path $env:LOCALAPPDATA 'Retyc'
foreach ($f in 'vault\token.sealed', 'spool\retyc-spool-1', 'webview\x', 'logs\agent.log', 'state.json') {
    New-Item (Join-Path $data $f) -ItemType File -Force | Out-Null
}
$config = Join-Path $data 'config.yaml'
if (-not (Test-Path $config)) { New-Item $config -ItemType File | Out-Null }

Invoke-Msi '/x'
Assert (-not (Test-Path $exe)) 'the agent is removed'
Assert (-not (Test-Path $shortcut)) 'the shortcut is removed'
Assert (-not (Test-Path $verb)) 'the Explorer menu item is removed'
Assert (-not (Get-ChildItem $data | Where-Object Name -ne 'config.yaml')) 'the login and the data are removed'
Assert (Test-Path $config) 'the settings are kept'
