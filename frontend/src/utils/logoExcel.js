const TINGGI = 56 // px di kop Excel
const LEBAR_MAKS = 160

/** Logo berwarna sebagai PNG untuk kop Excel; null bila belum diisi atau gagal dibaca, supaya ekspor tetap jalan. */
export async function logoExcel(url) {
  if (!url) return null
  try {
    const img = new Image()
    img.src = url
    await img.decode()
    const skala = Math.min(TINGGI / img.naturalHeight, LEBAR_MAKS / img.naturalWidth)
    const width = Math.round(img.naturalWidth * skala)
    const height = Math.round(img.naturalHeight * skala)
    const c = document.createElement('canvas')
    c.width = width * 4 // 4x ukuran tampil supaya tajam saat dicetak
    c.height = height * 4
    const ctx = c.getContext('2d')
    ctx.imageSmoothingQuality = 'high'
    ctx.drawImage(img, 0, 0, c.width, c.height)
    return { base64: c.toDataURL('image/png'), width, height }
  } catch {
    return null
  }
}
