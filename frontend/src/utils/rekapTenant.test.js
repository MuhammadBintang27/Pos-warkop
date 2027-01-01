import { expect, test } from 'vitest'
import { rekapPerTenant, totalRekap } from './rekapTenant'

const baris = [
  { tenantId: 1, nama: 'Sate', transaksi: 2, kotor: 100, diskon: 10, komisi: 9, setor: 81, disetorAt: '2026-12-02T10:00:00Z' },
  { tenantId: 1, nama: 'Sate', transaksi: 1, kotor: 50, diskon: 0, komisi: 5, setor: 45 },
  { tenantId: 1, nama: 'Sate', transaksi: 0, kotor: 0, diskon: 0, komisi: 0, setor: 0 },
  { tenantId: 9, nama: 'Nonaktif', transaksi: 1, kotor: 20, diskon: 0, komisi: 2, setor: 18 },
]

test('rekap per tenant: jumlah, status setor, tenant kosong dan nonaktif', () => {
  const r = rekapPerTenant([{ id: 1, nama: 'Sate' }, { id: 2, nama: 'Kopi' }], baris)
  expect(r.map((x) => x.nama)).toEqual(['Sate', 'Kopi', 'Nonaktif'])
  expect(r[0]).toMatchObject({ hari: 2, transaksi: 3, kotor: 150, diskon: 10, komisi: 14, setor: 126, disetor: 81, belumDisetor: 45 })
  expect(r[1].kotor).toBe(0)
  expect(totalRekap(baris)).toMatchObject({ hari: 3, kotor: 170, setor: 144, disetor: 81, belumDisetor: 63 })
})
