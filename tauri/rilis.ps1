# Membangun installer bertanda tangan, lalu menaruhnya beserta update.json di frontend/public/dl.
# Setelah di-commit dan di-push, PC kasir yang terpasang menawarkan versi ini. Naikkan versi dulu.
param([string]$Catatan = '', [string]$Kunci = 'D:\Dev\kunci\psdpos.key')
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
if (-not (Test-Path $Kunci)) { throw "Kunci tanda tangan tidak ada di $Kunci" }
$env:TAURI_SIGNING_PRIVATE_KEY = [IO.File]::ReadAllText($Kunci)
$env:TAURI_SIGNING_PRIVATE_KEY_PASSWORD = ''

npm run build
if ($LASTEXITCODE) { throw 'Build gagal' }

$versi = (Get-Content src-tauri\tauri.conf.json -Raw | ConvertFrom-Json).version
$exe = "src-tauri\target\release\bundle\nsis\PSD POS_${versi}_x64-setup.exe"
$dl = Join-Path $PSScriptRoot '..\frontend\public\dl'
Copy-Item $exe "$dl\pos-warkop-setup.exe"
$info = @{
  version   = $versi
  notes     = $Catatan
  pub_date  = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
  platforms = @{ 'windows-x86_64' = @{
      signature = [IO.File]::ReadAllText((Resolve-Path "$exe.sig")).Trim()
      url       = 'https://psdpos.paripurnasentosadigital.id/dl/pos-warkop-setup.exe'
    } }
}
# tanpa BOM: updater tidak bisa membaca JSON yang diawali BOM
[IO.File]::WriteAllText("$((Resolve-Path $dl).Path)\update.json", ($info | ConvertTo-Json -Depth 4))
Write-Host "Rilis $versi siap di frontend/public/dl. Commit dan push untuk menerbitkannya."
