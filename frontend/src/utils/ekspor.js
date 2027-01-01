import { buildPalette, contrastFor, hex500 } from '@/composables/useAppTheme'

// Ekspor tabel ke .xlsx. exceljs dimuat hanya saat tombol ditekan supaya tidak membebani halaman lain.
// sheets: [{ nama, kolom: [{ header, key, lebar?, uang? }], baris: [{...}], kop?, total? }]
// kop: { usaha, alamat, primary (warna tema), judul, info: [teks] } = pakai template laporan (kop, tabel bergaris, siap cetak A4).
// logo (opsional): hasil logoExcel, tampil di kiri kop setiap sheet laporan.
// total: true = baris terakhir adalah jumlah, ditulis sebagai rumus SUM.
const ABU = 'FF6B7280'
const argb = (hex) => 'FF' + hex.slice(1).toUpperCase()
const isi = (argb) => ({ type: 'pattern', pattern: 'solid', fgColor: { argb } })
const garis = (style, argb) => ({ style, color: { argb } })

function sheetLaporan(ws, { kop, kolom, baris, total }, logo) {
  const n = kolom.length
  // turunan warna tema: cukup gelap untuk teks dan garis di kertas putih, warna teks kepala mengikuti kontrasnya
  const warna = buildPalette(hex500(kop.primary))
  const [kuat, gelap, muda] = [700, 900, 100].map((k) => argb(warna[k]))
  const font = { name: 'Calibri', size: 11 }
  ws.columns = kolom.map((k) => ({ key: k.key, width: k.lebar ?? 13 }))

  const teks = (isiTeks, gaya, tinggi) => {
    const r = ws.addRow([isiTeks])
    r.height = tinggi
    r.getCell(1).font = { ...font, ...gaya }
    r.getCell(1).alignment = { vertical: 'middle' }
    return r
  }
  let batas = teks(kop.usaha, { size: 16, bold: true, color: { argb: gelap } }, logo ? (kop.alamat ? 28 : 48) : 24)
  if (kop.alamat) batas = teks(kop.alamat.replace(/\s*\n\s*/g, ', '), { size: 10, color: { argb: ABU } }, logo ? 20 : 16)
  if (logo) {
    ws.addImage(logo.id, { tl: { col: 0, row: 0 }, ext: { width: logo.width, height: logo.height }, editAs: 'oneCell' })
    // teks kop digeser ke kanan logo; satu indent Excel kira-kira 9 px
    for (let r = 1; r <= batas.number; r++) ws.getCell(r, 1).alignment = { vertical: 'middle', indent: Math.ceil((logo.width + 4) / 9) }
  }
  for (let i = 1; i <= n; i++) batas.getCell(i).border = { bottom: garis('medium', kuat) }
  ws.addRow([]).height = 8
  teks(kop.judul, { size: 13, bold: true }, 20)
  kop.info.forEach((t) => teks(t, { size: 10, color: { argb: ABU } }, 16))
  ws.addRow([]).height = 8

  const angka = kolom.map((k) => k.uang || typeof baris[0]?.[k.key] === 'number')
  const kepala = ws.addRow(kolom.map((k) => (k.uang ? `${k.header} (Rp)` : k.header)))
  kepala.height = 32
  const awal = kepala.number + 1
  ws.addRows(baris)
  const akhir = ws.rowCount

  for (let r = kepala.number; r <= akhir; r++) {
    if (r >= awal) ws.getRow(r).height = 20
    for (let i = 1; i <= n; i++) {
      const sel = ws.getCell(r, i)
      const kanan = angka[i - 1]
      sel.font = font
      sel.alignment = { vertical: 'middle', horizontal: kanan ? 'right' : 'left', indent: 1, wrapText: r === kepala.number || !kanan }
      sel.border = { bottom: garis('thin', 'FFD9DEE7') }
      if (kanan) sel.numFmt = '#,##0;-#,##0;"-"'
      if (r === kepala.number) {
        sel.font = { ...font, bold: true, color: { argb: argb(contrastFor(warna[700])) } }
        sel.fill = isi(kuat)
      } else if (r === akhir) {
        sel.font = { ...font, bold: true }
        sel.fill = isi(muda)
        sel.border = { top: garis('thin', kuat), bottom: garis('double', kuat) }
        if (total && kanan && typeof sel.value === 'number' && akhir > awal) {
          const huruf = ws.getColumn(i).letter
          sel.value = { formula: `SUM(${huruf}${awal}:${huruf}${akhir - 1})`, result: sel.value }
        }
      }
    }
  }

  ws.views = [{ showGridLines: false }] // tanpa freeze: garis pembatasnya memanjang melewati tabel
  Object.assign(ws.pageSetup, {
    paperSize: 9, orientation: n > 5 ? 'landscape' : 'portrait', fitToPage: true, fitToWidth: 1, fitToHeight: 0, horizontalCentered: true,
    printTitlesRow: `${kepala.number}:${kepala.number}`, margins: { left: 0.5, right: 0.5, top: 0.6, bottom: 0.7, header: 0.3, footer: 0.3 },
  })
  // & adalah kode khusus di footer Excel, jadi digandakan
  ws.headerFooter.oddFooter = `&L&9 ${(kop.usaha + ' - ' + kop.judul).replace(/&/g, '&&')}&R&9 Halaman &P dari &N`
}

export function buatWorkbook(ExcelJS, sheets, logo) {
  const wb = new ExcelJS.Workbook()
  const gambar = logo && { ...logo, id: wb.addImage({ base64: logo.base64, extension: 'png' }) }
  for (const s of sheets) {
    const ws = wb.addWorksheet(s.nama.slice(0, 31)) // batas nama sheet Excel
    if (s.kop) {
      sheetLaporan(ws, s, gambar)
      continue
    }
    ws.columns = s.kolom.map((k) => ({ header: k.header, key: k.key, width: k.lebar ?? Math.max(12, k.header.length + 4) }))
    ws.addRows(s.baris)
    ws.getRow(1).font = { bold: true }
    ws.views = [{ state: 'frozen', ySplit: 1 }]
    s.kolom.forEach((k, i) => {
      if (k.uang) ws.getColumn(i + 1).numFmt = '"Rp"#,##0'
    })
  }
  return wb
}

export async function unduhExcel(namaFile, sheets, logo) {
  const { default: ExcelJS } = await import('exceljs')
  const buf = await buatWorkbook(ExcelJS, sheets, logo).xlsx.writeBuffer()
  const url = URL.createObjectURL(new Blob([buf], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' }))
  const a = Object.assign(document.createElement('a'), { href: url, download: namaFile })
  a.click()
  URL.revokeObjectURL(url)
}
