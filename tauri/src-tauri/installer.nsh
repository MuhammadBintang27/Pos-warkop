; Tablet di WiFi warkop membuka server kasir di PC ini. Aturan untuk program (bukan hanya port) supaya Windows tidak
; menampilkan dialog firewall; kalau dialog itu ditolak, Windows membuat aturan blokir yang mengalahkan aturan izin.
!macro NSIS_HOOK_POSTINSTALL
  nsExec::Exec 'netsh advfirewall firewall delete rule name="PSD POS server kasir"'
  nsExec::Exec 'netsh advfirewall firewall add rule name="PSD POS server kasir" dir=in action=allow program="$INSTDIR\server\warkop.exe" protocol=TCP localport=8080 remoteip=localsubnet profile=any'
!macroend

!macro NSIS_HOOK_POSTUNINSTALL
  nsExec::Exec 'netsh advfirewall firewall delete rule name="PSD POS server kasir"'
!macroend
