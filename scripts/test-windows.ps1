# Regulus AI — suite completa en Windows (NOV-66, paso 48).
#
# Compila CADA paquete de test a un .exe dentro del workspace
# (.regulus-test/, nunca %TEMP%) y lo ejecuta, porque App Control
# bloquea los binarios temporales de `go test` (ver
# docs/windows-diagnosis.md: eventos 3077/3033/3118). Si un binario
# resulta bloqueado igual, el script imprime el diagnóstico accionable
# en vez de un "permission denied" mudo y sigue con el resto.
#
# GOTMPDIR apunta al SIDECAR fuera del repo (nunca %TEMP%, nunca el
# checkout): los .exe de test y los helpers que los tests ejecutan
# corren desde ahí sin bloqueos, y los t.TempDir() quedan fuera de
# cualquier checkout — si cayeran dentro, ResolveRoot devolvería la
# raíz del repo en vez del fixture y los tests leerían el store real
# (aislamiento roto).
#
# Uso: powershell -NoProfile -File scripts/test-windows.ps1 [-Packages "a b"] [-KeepBinaries] [-Strict] [-JsonReport <path>]
#
# -Strict (F15.5): los bloqueos de App Control también fallan (exit 1).
# Sin -Strict se reportan aparte con exit 0 salvo fallos reales (modo lab).
# -JsonReport: escribe el resumen versionado (test-windows-report-v1)
# con paquetes, veredictos y mecanismo para artefactos de CI.
param(
  [string]$Packages = "./internal/...",
  [switch]$KeepBinaries,
  [switch]$Strict,
  [string]$JsonReport = ""
)

$ErrorActionPreference = "Continue"
$root = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
# Paridad CI: el job windows-native fija REGULUS_STRICT_ENV=1 a nivel
# de job (los skips por herramienta ausente fallan). El script lo
# impone por defecto para que la corrida local evalúe lo mismo que
# CI; para permitir skips locales, exportá 0 antes de llamar.
if (-not $env:REGULUS_STRICT_ENV) {
  $env:REGULUS_STRICT_ENV = "1"
  Write-Host "REGULUS_STRICT_ENV=1 (paridad CI; override: `$env:REGULUS_STRICT_ENV='0')"
}
$outDir = Join-Path $root ".regulus-test"
New-Item -ItemType Directory -Force -Path $outDir | Out-Null
$env:GOTMPDIR = Join-Path (Split-Path -Parent $root) ".regulus-test-cache"
New-Item -ItemType Directory -Force -Path $env:GOTMPDIR | Out-Null

function Test-IsAppControlBlock($text) {
  return ($text -match "Control de aplicaciones" -or $text -match "blocked this file")
}

# Paquetes con pruebas Go (los que tienen *_test.go).
$pkgs = & go list @($Packages -split '\s+' | Where-Object { $_ -ne '' }) 2>$null | Where-Object { $_ -like "regulus-ai/internal/*" }
if (-not $pkgs) { throw "go list devolvió vacío para $Packages" }

$failed = @()
$blocked = @()
$passed = 0
$skipped = @()
$results = @()
foreach ($pkg in $pkgs) {
  $name = ($pkg -replace "regulus-ai/internal/", "") -replace "/", "."
  if ([string]::IsNullOrEmpty($name)) { $name = "root" }
  $exe = Join-Path $outDir ("test-" + $name + ".exe")
  $build = & go test -c -o $exe $pkg 2>&1
  if ($LASTEXITCODE -ne 0) {
    # Sin tests compilables no hay nada que correr (p. ej. paquetes solo-biblioteca).
    if ($build -match "no test files") { $skipped += $pkg; continue }
    $failed += "${pkg}: COMPILE FAIL :: ${build}"
    $results += [pscustomobject]@{package=$pkg; verdict="FAIL"; detail="compile: $($build -join ' ')"}
    continue
  }
  # Nota: los args van por splatting (@(...)): PowerShell parte
  # "-test.count=1" en "-test" + ".count=1" si se pasa directo.
  # CWD = directorio del paquete: `go test` corre con CWD en el paquete y
  # varios tests leen archivos relativos (protocol usa ..\.. como raíz).
  # Correr desde la raíz del repo los rompe sin que el producto falle.
  $pkgDir = Join-Path $root ($pkg -replace "regulus-ai/", "")
  Push-Location $pkgDir
  try {
    $run = & $exe @('-test.count=1') 2>&1
    $code = $LASTEXITCODE
  } finally {
    Pop-Location
  }
  $text = ($run -join "`n")
  # Nota: si App Control bloquea el .exe, PowerShell lanza
  # NativeCommandFailed y $LASTEXITCODE queda con el valor viejo
  # (0 del go build) — por eso el texto manda: un bloqueo nunca es PASS.
  if (($code -ne 0 -and (Test-IsAppControlBlock $text)) -or ($text -match "NativeCommandFailed")) {
    $blocked += $pkg
    $results += [pscustomobject]@{package=$pkg; verdict="BLOCKED"; detail="App Control: ver CodeIntegrity Operational 3033/3077/3089/3118"}
    Write-Host "BLOCKED (App Control): $pkg"
    Write-Host "  Diagnóstico: CodeIntegrity Operational, eventos 3033/3077/3089/3118 con ruta, hash y firmante."
    Write-Host "  Ver docs/windows-diagnosis.md. Reintentar en ventana limpia o validar en WSL: wsl go test $pkg"
    continue
  }
  if ($code -ne 0) {
    $failed += "${pkg}: FAIL :: ${text}"
    $results += [pscustomobject]@{package=$pkg; verdict="FAIL"; detail=$text}
    continue
  }
  $passed++
  $results += [pscustomobject]@{package=$pkg; verdict="PASS"; detail=""}
  Write-Host "PASS: $pkg"
}

if (-not $KeepBinaries) { Remove-Item (Join-Path $outDir "test-*.exe") -ErrorAction SilentlyContinue }

Write-Host ""
Write-Host "windows-suite: ${passed} paquetes PASS, $($failed.Count) FAIL, $($blocked.Count) bloqueados por App Control"
foreach ($f in $failed) { Write-Host "FAIL: $f" }
foreach ($b in $blocked) { Write-Host "BLOCKED: $b" }
# Sin -Strict los bloqueos de App Control no son rojos funcionales: se
# reportan aparte para el laboratorio (paso 48 exige distinguirlos) y el
# exit solo falla por fallos reales. Con -Strict (F15.5, CI con gates)
# todo bloqueo o fallo es rojo: una ejecución parcial nunca aparece verde.
if ($JsonReport -ne "") {
  $report = [pscustomobject]@{
    version = "test-windows-report-v1"
    strict  = [bool]$Strict
    passed  = $passed
    failed  = @($failed)
    blocked = @($blocked)
    skipped = @($skipped)
    results = @($results)
  }
  # UTF-8 sin BOM: artefacto portable para CI y herramientas externas.
  [System.IO.File]::WriteAllText($JsonReport, ($report | ConvertTo-Json -Depth 4), (New-Object System.Text.UTF8Encoding $false))
  Write-Host "evidence: report saved to $JsonReport"
}
if ($failed.Count -gt 0) { exit 1 }
if ($Strict -and $blocked.Count -gt 0) { exit 1 }
exit 0
