<script setup>
import { computed, ref } from 'vue'
import { get } from '@/api/http'
import { useRun } from '@/composables/useRun'
import { unduhExcel } from '@/utils/ekspor'
import { logoExcel } from '@/utils/logoExcel'
import { hari, rp, ymd } from '@/utils/format'
import { rekapPerTenant, sheetRekap, totalRekap } from '@/utils/rekapTenant'
import { usePengaturanStore } from '@/stores/pengaturan'

// harian: respons /laporan/tenant/harian; status: label dan warna tag per status closing
const props = defineProps({ harian: Object, tenant: Array, status: Object })
const rentang = defineModel('rentang')

const run = useRun()
const peng = usePengaturanStore()
const pilih = ref(null)
const mengunduh = ref(false)

const tanggalIndo = (s) => s.split('-').reverse().join('/')
const rekap = computed(() => rekapPerTenant(props.tenant, props.harian.baris))
const terpilih = computed(() => rekap.value.find((r) => r.id === pilih.value) ?? null)
const perHari = computed(() =>
  props.harian.baris
    .filter((b) => (b.transaksi || b.closingId) && (!terpilih.value || b.tenantId === terpilih.value.id))
    .sort((a, b) => a.tanggal.localeCompare(b.tanggal) || a.tenantId - b.tenantId),
)
const total = computed(() => totalRekap(perHari.value))

// satu bulan penuh; bulan berjalan sampai hari ini
const rentangBulan = (d) => {
  const akhir = new Date(d.getFullYear(), d.getMonth() + 1, 0)
  return [new Date(d.getFullYear(), d.getMonth(), 1), akhir < hari() ? akhir : hari()]
}
const bulan = computed({
  get: () => {
    const [a, b] = rentang.value ?? []
    if (!a || !b) return null
    const r = rentangBulan(a)
    return ymd(a) === ymd(r[0]) && ymd(b) === ymd(r[1]) ? r[0] : null // rentang bebas: pemilih bulan kosong
  },
  set: (d) => d && (rentang.value = rentangBulan(d)),
})

async function excel() {
  mengunduh.value = true
  await run(async () => {
    const { dari, sampai } = props.harian
    const tenant = terpilih.value
    const isi = { usaha: peng.settings, dari, sampai, tenant, rekap: rekap.value, perHari: perHari.value, label: (s) => props.status[s]?.label ?? s }
    if (tenant) isi.detail = await get('/laporan/tenant/detail', { params: { dari, sampai, tenantId: tenant.id } })
    const nama = tenant ? tenant.nama.replace(/[^\p{L}\p{N}]+/gu, '-') : 'semua-tenant'
    await unduhExcel(`rekap-${nama}-${dari}_${sampai}.xlsx`, sheetRekap(isi), await logoExcel(peng.settings.logo))
  })
  mengunduh.value = false
}
</script>

<template>
  <section class="panel box">
    <div class="bar">
      <Select v-model="pilih" :options="rekap" option-label="nama" option-value="id" placeholder="Semua tenant" show-clear class="pilih" />
      <DatePicker v-model="bulan" view="month" date-format="MM yy" :max-date="hari()" :manual-input="false" show-icon placeholder="Pilih bulan" />
      <span class="redup">atau</span>
      <DatePicker v-model="rentang" selection-mode="range" date-format="dd/mm/yy" :max-date="hari()" :manual-input="false" show-icon placeholder="Pilih tanggal" class="tanggal" />
      <Button label="Unduh Excel" icon="pi pi-file-excel" :loading="mengunduh" :disabled="!perHari.length" class="kanan" @click="excel" />
    </div>
    <small v-if="harian.dari" class="redup">
      Periode {{ tanggalIndo(harian.dari) }} - {{ tanggalIndo(harian.sampai) }}. Untuk tanggal bebas, klik tanggal awal lalu tanggal akhir.
    </small>

    <DataTable v-if="!terpilih" :value="rekap" size="small" table-style="min-width: 900px" empty-message="Belum ada tenant">
      <Column header="Tenant" footer="Total">
        <template #body="{ data: r }"><Button :label="r.nama" link class="nama" @click="pilih = r.id" /></template>
      </Column>
      <Column field="hari" header="Hari jualan" />
      <Column field="transaksi" header="Bill" :footer="String(total.transaksi)" />
      <Column header="Penjualan" :footer="rp(total.kotor)"><template #body="{ data: r }">{{ rp(r.kotor) }}</template></Column>
      <Column header="Diskon" :footer="rp(total.diskon)"><template #body="{ data: r }">{{ rp(r.diskon) }}</template></Column>
      <Column header="Komisi tempat" :footer="rp(total.komisi)"><template #body="{ data: r }">{{ rp(r.komisi) }}</template></Column>
      <Column header="Setor ke tenant" :footer="rp(total.setor)"><template #body="{ data: r }">{{ rp(r.setor) }}</template></Column>
      <Column header="Belum disetor" :footer="rp(total.belumDisetor)"><template #body="{ data: r }">{{ rp(r.belumDisetor) }}</template></Column>
    </DataTable>

    <DataTable v-else :value="perHari" size="small" table-style="min-width: 800px" empty-message="Belum ada penjualan tenant ini pada rentang ini">
      <Column header="Tanggal" footer="Total"><template #body="{ data: b }">{{ tanggalIndo(b.tanggal) }}</template></Column>
      <Column field="transaksi" header="Bill" :footer="String(total.transaksi)" />
      <Column header="Penjualan" :footer="rp(total.kotor)"><template #body="{ data: b }">{{ rp(b.kotor) }}</template></Column>
      <Column header="Diskon" :footer="rp(total.diskon)"><template #body="{ data: b }">{{ rp(b.diskon) }}</template></Column>
      <Column header="Komisi tempat" :footer="rp(total.komisi)"><template #body="{ data: b }">{{ rp(b.komisi) }}</template></Column>
      <Column header="Setor ke tenant" :footer="rp(total.setor)"><template #body="{ data: b }">{{ rp(b.setor) }}</template></Column>
      <Column header="Status"><template #body="{ data: b }"><Tag :value="status[b.status].label" :severity="status[b.status].severity" /></template></Column>
    </DataTable>

    <small class="redup">
      Hari yang sudah di-closing memakai angka saat closing. {{ terpilih ? 'Excel juga berisi penjualan per menu.' : 'Excel juga berisi rincian per hari. Tekan nama tenant untuk laporan khusus tenant itu.' }}
    </small>
  </section>
</template>

<style scoped>
.box {
  padding: 14px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.bar {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
}
.kanan {
  margin-left: auto;
}
.pilih {
  min-width: 220px;
}
.tanggal {
  min-width: 250px;
}
.nama {
  padding: 0;
}
.redup {
  color: var(--p-text-muted-color);
}
</style>
