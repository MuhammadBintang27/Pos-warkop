const KOSONG = { hari: 0, transaksi: 0, kotor: 0, diskon: 0, komisi: 0, setor: 0, disetor: 0, belumDisetor: 0 }

function tambah(r, b) {
  if (b.transaksi) r.hari++ // baris tanpa transaksi hanya penanda bill yang belum dibayar
  for (const k of ['transaksi', 'kotor', 'diskon', 'komisi', 'setor']) r[k] += b[k]
  r[b.disetorAt ? 'disetor' : 'belumDisetor'] += b.setor
  return r
}

export const totalRekap = (baris) => baris.reduce(tambah, { ...KOSONG })

// Satu baris per tenant. Tenant aktif tanpa penjualan tetap tampil; tenant nonaktif tampil bila punya penjualan di rentang ini.
export function rekapPerTenant(tenant, baris) {
  const m = new Map(tenant.map((t) => [t.id, { ...KOSONG, id: t.id, nama: t.nama }]))
  for (const b of baris) {
    if (!m.has(b.tenantId)) m.set(b.tenantId, { ...KOSONG, id: b.tenantId, nama: b.nama })
    tambah(m.get(b.tenantId), b)
  }
  return [...m.values()]
}

// ---------- isi file Excel ----------
const uang = (header, key) => ({ header, key, uang: true, lebar: 17 })
const NAMA = { header: 'Tenant', key: 'nama', lebar: 28 }
const ANGKA = [{ header: 'Bill', key: 'transaksi', lebar: 9 }, uang('Penjualan', 'kotor'), uang('Diskon', 'diskon'), uang('Komisi tempat', 'komisi'), uang('Setor ke tenant', 'setor')]
const tanggalPanjang = (s) => new Date(`${s}T00:00`).toLocaleDateString('id-ID', { day: 'numeric', month: 'long', year: 'numeric' })

// usaha: pengaturan usaha; tenant: baris rekap tenant terpilih beserta detail per menunya, kosong untuk semua tenant.
// perHari: baris harian yang sudah disaring; label: status closing -> teks.
export function sheetRekap({ usaha, dari, sampai, rekap, perHari, label, tenant, detail }) {
  const jumlah = totalRekap(perHari)
  const periode = dari === sampai ? tanggalPanjang(dari) : `${tanggalPanjang(dari)} - ${tanggalPanjang(sampai)}`
  const kop = (judul, ...info) => ({
    usaha: usaha.namaUsaha,
    alamat: usaha.alamat,
    primary: usaha.primary,
    judul,
    info: [...(tenant ? [`Tenant: ${tenant.nama}`] : []), `Periode: ${periode}`, ...info],
  })
  const harian = {
    nama: 'Per hari',
    kop: kop('Rincian Penjualan per Hari'),
    total: true,
    kolom: [{ header: 'Tanggal', key: 'tanggal', lebar: 14 }, ...(tenant ? [] : [NAMA]), ...ANGKA, { header: 'Status', key: 'status', lebar: 27 }],
    baris: [
      ...perHari.map((b) => ({ ...b, tanggal: b.tanggal.split('-').reverse().join('/'), status: label(b.status) })),
      { ...jumlah, tanggal: 'Total' },
    ],
  }
  if (!tenant) {
    return [
      {
        nama: 'Rekap tenant',
        kop: kop('Laporan Penjualan Tenant'),
        total: true,
        kolom: [NAMA, { header: 'Hari jualan', key: 'hari', lebar: 10 }, ...ANGKA, uang('Sudah disetor', 'disetor'), uang('Belum disetor', 'belumDisetor')],
        baris: [...rekap, { ...jumlah, nama: 'Total', hari: null }],
      },
      harian,
    ]
  }
  return [
    {
      nama: 'Ringkasan',
      kop: kop('Laporan Penjualan Tenant', `${jumlah.hari} hari jualan, ${jumlah.transaksi} bill`),
      kolom: [{ header: 'Keterangan', key: 'k', lebar: 48 }, { ...uang('Jumlah', 'v'), lebar: 26 }],
      baris: [
        { k: 'Penjualan', v: jumlah.kotor },
        { k: 'Diskon', v: -jumlah.diskon },
        { k: 'Penjualan setelah diskon', v: jumlah.kotor - jumlah.diskon },
        { k: 'Komisi tempat', v: -jumlah.komisi },
        { k: 'Setor ke tenant', v: jumlah.setor },
        { k: 'Sudah disetor', v: -jumlah.disetor },
        { k: 'Belum disetor', v: jumlah.belumDisetor },
      ],
    },
    harian,
    {
      nama: 'Per menu',
      kop: kop('Penjualan per Menu'),
      total: true,
      kolom: [{ header: 'Menu', key: 'nama', lebar: 34 }, { header: 'Terjual', key: 'qty', lebar: 11 }, uang('Nilai', 'nilai'), { header: 'Dibatalkan', key: 'batalQty', lebar: 13 }, uang('Nilai batal', 'batalNilai')],
      baris: [...detail.menu, { ...detail, nama: 'Total' }],
    },
  ]
}
