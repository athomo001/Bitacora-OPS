# Versión para Windows de scripts/migrar-legacy.sh (ver docs/migracion-legacy.md).
# Usa el Git Bash instalado (no el bash de WSL) y deja el mismo resultado.
#
#   .\scripts\migrar-legacy.ps1 BAK\backup-<fecha>.zip              ensayo: muestra el reporte y deshace todo
#   .\scripts\migrar-legacy.ps1 BAK\backup-<fecha>.zip -Generar     además deja el respaldo 2.0 en respaldos\etl-salida\
#
# Necesita: Git for Windows, Go, Docker con bitacora-ops-db arriba y `migrate`
# (go install -tags postgres github.com/golang-migrate/migrate/v4/cmd/migrate@latest).
param(
    [Parameter(Mandatory = $true, Position = 0)][string]$Respaldo,
    [switch]$Generar
)
$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot

$bash = @("$env:ProgramFiles\Git\bin\bash.exe", "${env:ProgramFiles(x86)}\Git\bin\bash.exe", "$env:LOCALAPPDATA\Programs\Git\bin\bash.exe") |
    Where-Object { Test-Path $_ } | Select-Object -First 1
if (-not $bash) { throw 'No encuentro Git Bash. Instala Git for Windows (https://git-scm.com/download/win).' }

# La ruta puede venir relativa a donde estás parado; se vuelve absoluta antes de pasar a bash.
$zip = Resolve-Path -LiteralPath $Respaldo -ErrorAction SilentlyContinue
if (-not $zip) { throw "No existe el respaldo: $Respaldo (escríbelo sin barra inicial, por ejemplo BAK\backup-....zip)" }
$zipPosix = ($zip.Path -replace '\\', '/')

# `migrate` y `go` suelen estar en %USERPROFILE%\go\bin.
$env:PATH = "$env:PATH;$env:USERPROFILE\go\bin"
foreach ($tool in 'docker', 'go', 'migrate') {
    if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) { throw "Falta '$tool' en el PATH." }
}

Set-Location $repo
$args = @('scripts/migrar-legacy.sh', $zipPosix)
if ($Generar) { $args += '--generar' }
& $bash @args
exit $LASTEXITCODE
