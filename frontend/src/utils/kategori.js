export const KATEGORI_PENGELUARAN = [
  { value: 'bahan', label: 'Belanja bahan' },
  { value: 'operasional', label: 'Operasional (listrik, air, gas)' },
  { value: 'sewa', label: 'Sewa' },
  { value: 'transport', label: 'Transport' },
  { value: 'perawatan', label: 'Perawatan dan perbaikan' },
  { value: 'lainnya', label: 'Lainnya' },
]

// dicatat otomatis (refund bill, tandai disetor), jadi tidak ada di pilihan input manual dan tidak bisa diubah
export const KATEGORI_OTOMATIS = [
  { value: 'refund', label: 'Refund bill' },
  { value: 'setoran', label: 'Setoran tenant' },
]
export const labelKategori = (v) => [...KATEGORI_PENGELUARAN, ...KATEGORI_OTOMATIS].find((k) => k.value === v)?.label ?? v
