# Menyiapkan isi installer di src-tauri/sumber: frontend, server Go (warkop.exe), dan MariaDB.
# Jalankan dari PowerShell (bukan Git Bash). Dipanggil otomatis oleh `npm run build`.
param([string]$MariaDB = 'D:\Dev\mariadb-11.4')
$ErrorActionPreference = 'Stop'
$akar = Split-Path -Parent $PSScriptRoot
$sumber = Join-Path $PSScriptRoot 'src-tauri\sumber'

if (-not (Test-Path "$MariaDB\bin\mariadbd.exe")) {
  throw "MariaDB tidak ditemukan di $MariaDB. Ekstrak ZIP MariaDB 11.4 (Windows x86_64) ke sana, atau jalankan: .\siapkan.ps1 -MariaDB <folder>"
}
Remove-Item -Recurse -Force $sumber -ErrorAction SilentlyContinue
New-Item -ItemType Directory -Force "$sumber\server", "$sumber\mariadb\bin" | Out-Null

Push-Location "$akar\frontend"
npm run build
if ($LASTEXITCODE) { Pop-Location; throw 'Build frontend gagal' }
Pop-Location
Copy-Item -Recurse "$akar\frontend\dist" "$sumber\server\dist"
# installer desktop tidak perlu memuat dirinya sendiri; APK tetap ikut supaya tablet dapat pembaruan dari PC kasir
Remove-Item -Force "$sumber\server\dist\dl\*.exe" -ErrorAction SilentlyContinue

Push-Location "$akar\backend"
$env:CGO_ENABLED = '0'; $env:GOOS = 'windows'; $env:GOARCH = 'amd64'
go build -ldflags '-s -w' -o "$sumber\server\warkop.exe" ./cmd/server
if ($LASTEXITCODE) { Pop-Location; throw 'Build server Go gagal' }
Pop-Location

# hanya yang dipakai: server, pembuat database pertama, alat shutdown, DLL-nya, dan share (pesan galat, charset).
# mysqld.exe: nama lama server yang dipanggil mariadb-install-db saat membuat database pertama; mariadb-dump: cadangan harian
foreach ($f in 'mariadbd.exe', 'mysqld.exe', 'mariadb-install-db.exe', 'mariadb-admin.exe', 'mariadb-dump.exe') { Copy-Item "$MariaDB\bin\$f" "$sumber\mariadb\bin\" }
Copy-Item "$MariaDB\bin\*.dll" "$sumber\mariadb\bin\"
Copy-Item -Recurse "$MariaDB\share" "$sumber\mariadb\share"

$mb = [math]::Round(((Get-ChildItem -Recurse $sumber | Measure-Object Length -Sum).Sum) / 1MB)
Write-Host "Siap: $sumber ($mb MB)"
