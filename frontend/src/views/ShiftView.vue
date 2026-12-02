<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { get } from '@/api/http'
import { useRun } from '@/composables/useRun'
import { usePengaturanStore } from '@/stores/pengaturan'
import { cetakShift } from '@/utils/cetak'
import { unduhExcel } from '@/utils/ekspor'
import { labelKategori } from '@/utils/kategori'
import { hari, rp, tgl, ymd } from '@/utils/format'
import { opsiSumbu, PALET, singkat, warna } from '@/utils/grafik'

const PRESET = [
  { label: 'Hari ini', range: () => [hari(), hari()] },
  { label: '7 hari', range: () => [hari(-6), hari()] },
  { label: 'Bulan ini', range: () => [new Date(new Date().getFullYear(), new Date().getMonth(), 1), hari()] },
  { label: '3 bulan', range: () => [hari(-89), hari()] },
]

const run = useRun()
const peng = usePengaturanStore()
const rentang = ref([hari(-29), hari()])
const kasir = ref(null)
const hanyaSelisih = ref(false)
const tanggalBuka = ref(null) // 'YYYY-MM-DD' yang sedang dibuka; null = daftar tanggal
const data = ref({ items: [], total: 0, totalSelisih: 0 })
const users = ref([])
const loading = ref(false)
const detail = ref(null)
const detailBuka = ref(false)

const params = () => {
  const [dari, sampai] = rentang.value
  const q = { dari: ymd(dari), sampai: ymd(sampai || dari), semua: true }
  if (kasir.value) q.kasir = kasir.value
  if (hanyaSelisih.value) q.selisih = true
  return q
}

async function muat() {
  if (!rentang.value[0]) return
  loading.value = true
  await run(async () => (data.value = await get('/shift', { params: params() })))
  loading.value = false
}

watch([rentang, kasir, hanyaSelisih], () => {
  if (rentang.value[1] === null) return
  tanggalBuka.value = null
  muat()
})

async function lihat(s) {
  detail.value = null
  detailBuka.value = true
  await run(async () => (detail.value = await get(`/shift/${s.id}`)))
}

const jam = (t) => new Date(t).toLocaleTimeString('id-ID', { hour: '2-digit', minute: '2-digit' })
// shift berjalan: lama sejak dibuka sampai sekarang (dihitung saat data dimuat)
const durasi = (s) => {
  const menit = Math.round((new Date(s.tutupAt ?? Date.now()) - new Date(s.bukaAt)) / 60000)
  return `${Math.floor(menit / 60)} j ${menit % 60} m`
}
const tagSelisih = (s) => (s.selisih == null ? null : s.selisih === 0 ? 'success' : s.selisih > 0 ? 'warn' : 'danger')
const kasirOpsi = computed(() => users.value.filter((u) => u.role === 'kasir' || u.role === 'owner'))

// satu baris per tanggal shift dibuka, jadi shift yang lewat tengah malam tetap satu hari; shift terbaru di atas
const perHari = computed(() => {
  const peta = new Map()
  for (const s of data.value.items) {
    const tanggal = ymd(new Date(s.bukaAt))
    let h = peta.get(tanggal)
    if (!h) peta.set(tanggal, (h = { tanggal, shift: [], bill: 0, penjualan: 0, tunai: 0, keluar: 0, selisih: null, berjalan: false, laci: 0, metode: {} }))
    h.shift.unshift(s) // dalam satu hari: pagi dulu
    h.bill += s.bill
    h.penjualan += s.penjualan
    h.tunai += s.tunai
    h.keluar += s.keluar
    if (s.selisih != null) h.selisih = (h.selisih ?? 0) + s.selisih
    if (!s.tutupAt) {
      h.berjalan = true
      h.laci += perkiraanLaci(s)
    }
    for (const m of s.perMetode ?? []) h.metode[m.metode] = (h.metode[m.metode] ?? 0) + m.total
  }
  return [...peta.values()]
})
// kas sistem belum ada selama shift buka; rumusnya sama dengan kas sistem saat tutup
const perkiraanLaci = (s) => s.kasAwal + s.tunai - s.keluar
const LABEL_METODE = { tunai: 'Tunai', qris: 'QRIS', transfer: 'Transfer', kasbon: 'Kasbon', debit: 'Debit' }
// warna tetap per metode (bukan per urutan), supaya Tunai selalu berwarna sama di tanggal mana pun
const WARNA_METODE = { tunai: PALET[1], qris: PALET[0], transfer: PALET[4], kasbon: PALET[2], debit: PALET[5] }
const metodeHari = computed(() => {
  const h = hariBuka.value
  if (!h || !h.penjualan) return []
  return Object.entries(h.metode)
    .sort((a, b) => b[1] - a[1])
    .map(([metode, total]) => ({ metode, label: LABEL_METODE[metode] ?? metode, total, persen: Math.round((total / h.penjualan) * 100), warna: WARNA_METODE[metode] ?? PALET[8] }))
})
const metodeChart = computed(() => ({
  data: {
    labels: metodeHari.value.map((m) => m.label),
    datasets: [{ data: metodeHari.value.map((m) => m.total), backgroundColor: metodeHari.value.map((m) => m.warna), borderWidth: 2, borderColor: warna().latar }],
  },
  options: {
    maintainAspectRatio: false,
    cutout: '68%',
    plugins: { legend: { display: false }, tooltip: { callbacks: { label: (c) => `${c.label}: ${rp(c.parsed)}` } } },
  },
}))
const hariBuka = computed(() => perHari.value.find((h) => h.tanggal === tanggalBuka.value) ?? null)

// ---- grafik hari itu: dari analitik laporan (seluruh hari, tidak ikut filter kasir) ----
const analitik = ref(null)
watch(tanggalBuka, async (t) => {
  analitik.value = null
  if (!t) return
  await run(async () => {
    const a = await get('/laporan/analitik', { params: { dari: t, sampai: t, bagian: 'waktu' } })
    if (tanggalBuka.value === t) analitik.value = a // abaikan jawaban lama bila tanggal sudah diganti
  })
})
const jamChart = computed(() => {
  const j = analitik.value?.jamRamai ?? []
  if (!j.length) return null
  const per = {}
  for (const x of j) {
    per[x.jam] ??= { omzet: 0, bill: 0 }
    per[x.jam].omzet += x.omzet
    per[x.jam].bill += x.bill
  }
  const jamAda = Object.keys(per).map(Number)
  const jam = Array.from({ length: Math.max(...jamAda) - Math.min(...jamAda) + 1 }, (_, i) => Math.min(...jamAda) + i)
  const w = warna()
  return {
    data: {
      labels: jam.map((h) => `${String(h).padStart(2, '0')}.00`),
      datasets: [{ label: 'Penjualan', data: jam.map((h) => per[h]?.omzet ?? 0), backgroundColor: w.primary, borderRadius: 4, maxBarThickness: 36 }],
    },
    options: opsiSumbu(w, {
      plugins: {
        legend: { display: false },
        tooltip: { callbacks: { label: (c) => `${rp(c.parsed.y)} · ${per[jam[c.dataIndex]]?.bill ?? 0} bill` } },
      },
    }),
  }
})
// kategori dan tenant: batang mendatar satu warna, urut terbesar (nama di sumbu, bukan di warna)
function barMendatar(list) {
  if (!list?.length) return null
  const w = warna()
  const top = [...list].sort((a, b) => b.total - a.total).slice(0, 8)
  return {
    tinggi: Math.max(160, top.length * 38),
    data: { labels: top.map((x) => x.nama), datasets: [{ label: 'Penjualan', data: top.map((x) => x.total), backgroundColor: w.primary, borderRadius: 4, maxBarThickness: 22 }] },
    options: opsiSumbu(w, {
      indexAxis: 'y',
      plugins: { legend: { display: false }, tooltip: { callbacks: { label: (c) => `${rp(c.parsed.x)} · ${top[c.dataIndex].qty} porsi` } } },
      scales: { x: { ticks: { color: w.teks, callback: singkat }, grid: { color: w.garis } }, y: { ticks: { color: w.teks }, grid: { display: false } } },
    }),
  }
}
const kategoriChart = computed(() => barMendatar(analitik.value?.kategori))
const tenantChart = computed(() => barMendatar(analitik.value?.tenant))
const namaTanggal = (t) => new Date(`${t}T00:00`).toLocaleDateString('id-ID', { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' })
const tersaring = computed(() => !!kasir.value || hanyaSelisih.value)

const cetak = () => run(async () => (await cetakShift(detail.value, peng.settings)) && null, 'Laporan shift dicetak')

async function excel() {
  await run(async () => {
    const [dari, sampai] = rentang.value
    await unduhExcel(`shift-${ymd(dari)}_${ymd(sampai || dari)}.xlsx`, [
      {
        nama: 'Shift',
        kolom: [
          { header: 'No.', key: 'id' }, { header: 'Dibuka oleh', key: 'kasir', lebar: 18 }, { header: 'Buka', key: 'buka', lebar: 20 },
          { header: 'Ditutup oleh', key: 'tutupOleh', lebar: 18 }, { header: 'Tutup', key: 'tutup', lebar: 20 }, { header: 'Bill', key: 'bill' },
          { header: 'Penjualan', key: 'penjualan', uang: true, lebar: 16 }, { header: 'Tunai masuk', key: 'tunai', uang: true, lebar: 16 },
          { header: 'Pengeluaran', key: 'keluar', uang: true, lebar: 16 }, { header: 'Kas sistem', key: 'kasSistem', uang: true, lebar: 16 },
          { header: 'Kas dihitung', key: 'kasHitung', uang: true, lebar: 16 }, { header: 'Selisih', key: 'selisih', uang: true, lebar: 14 },
        ],
        baris: data.value.items.map((s) => ({ ...s, buka: tgl(s.bukaAt), tutup: s.tutupAt ? tgl(s.tutupAt) : 'berjalan' })),
      },
    ])
  }, 'Excel diunduh')
}

onMounted(() => {
  muat()
  run(async () => (users.value = await get('/users')))
})
</script>

<template>
  <div class="stack gap">
    <PageHeader icon="pi pi-clock" title="Riwayat Shift" subtitle="Buka-tutup kasir, penjualan, dan selisih kas per shift">
      <button v-for="p in PRESET" :key="p.label" class="pill" @click="rentang = p.range()">{{ p.label }}</button>
      <DatePicker v-model="rentang" selection-mode="range" date-format="dd/mm/yy" :manual-input="false" show-icon placeholder="Pilih tanggal" />
      <Button label="Excel" icon="pi pi-file-excel" severity="secondary" outlined :disabled="!data.total" @click="excel" />
    </PageHeader>

    <div v-if="!hariBuka" class="stats">
      <StatCard icon="pi pi-clock" label="Jumlah shift" :value="String(data.total)" />
      <StatCard icon="pi pi-exclamation-circle" label="Total selisih kas" :value="rp(data.totalSelisih)" />
    </div>

    <section class="panel box">
      <div class="filters">
        <!-- tingkat 2: navigasi balik dan judul tanggal satu baris dengan filter -->
        <template v-if="hariBuka">
          <Button icon="pi pi-arrow-left" severity="secondary" text rounded aria-label="Semua tanggal" title="Semua tanggal" @click="tanggalBuka = null" />
          <span class="judul">
            <strong>{{ namaTanggal(hariBuka.tanggal) }}</strong>
            <small class="redup">{{ hariBuka.shift.length }} shift</small>
          </span>
          <Tag v-if="hariBuka.berjalan" value="Berjalan" severity="info" />
          <span class="kanan" />
        </template>
        <Select v-model="kasir" :options="kasirOpsi" option-label="nama" option-value="id" placeholder="Semua kasir" show-clear class="kasir" />
        <label class="cek"><Checkbox v-model="hanyaSelisih" binary input-id="selisih" /><span>Hanya yang ada selisih kas</span></label>
      </div>
      <small v-if="tersaring" class="redup">Angka di bawah hanya menjumlahkan shift yang lolos filter.</small>

      <!-- tingkat 1: daftar tanggal -->
      <DataTable
        v-if="!hariBuka"
        :value="perHari"
        :loading="loading"
        size="small"
        paginator
        :rows="20"
        :always-show-paginator="false"
        scrollable
        row-hover
        class="tanggal"
        empty-message="Tidak ada shift pada rentang ini"
        @row-click="(e) => (tanggalBuka = e.data.tanggal)"
      >
        <Column header="Tanggal">
          <template #body="{ data: h }">
            <Button :label="namaTanggal(h.tanggal)" link class="pilih-tanggal" @click.stop="tanggalBuka = h.tanggal" />
            <Tag v-if="h.berjalan" value="Berjalan" severity="info" />
          </template>
        </Column>
        <Column header="Shift"><template #body="{ data: h }">{{ h.shift.length }}</template></Column>
        <Column header="Penjualan"><template #body="{ data: h }">{{ rp(h.penjualan) }}</template></Column>
        <Column header="Selisih">
          <template #body="{ data: h }"><Tag v-if="tagSelisih(h)" :value="rp(h.selisih)" :severity="tagSelisih(h)" /></template>
        </Column>
        <Column><template #body><i class="pi pi-chevron-right redup" /></template></Column>
      </DataTable>

      <!-- tingkat 2: total hari itu, lalu per shift -->
      <div v-else class="stack hari">
        <div class="stats">
          <StatCard icon="pi pi-wallet" label="Total penjualan" :value="rp(hariBuka.penjualan)" />
          <StatCard icon="pi pi-receipt" label="Bill lunas" :value="String(hariBuka.bill)" />
          <StatCard icon="pi pi-chart-bar" label="Rata-rata per bill" :value="hariBuka.bill ? rp(Math.round(hariBuka.penjualan / hariBuka.bill)) : '—'" />
          <StatCard icon="pi pi-money-bill" label="Tunai masuk" :value="rp(hariBuka.tunai)" />
          <StatCard icon="pi pi-send" label="Pengeluaran dari laci" :value="rp(hariBuka.keluar)" />
          <!-- selama ada shift buka, yang berguna adalah perkiraan uang di laci; selisih baru ada setelah ditutup -->
          <StatCard v-if="hariBuka.berjalan" icon="pi pi-inbox" label="Perkiraan uang di laci" :value="rp(hariBuka.laci)" />
          <StatCard v-else icon="pi pi-exclamation-circle" label="Selisih kas" :value="hariBuka.selisih != null ? rp(hariBuka.selisih) : '—'" />
        </div>

        <section class="kartu">
          <h3><i class="pi pi-clock" />Per shift</h3>
          <div class="daftar-shift">
            <article v-for="(s, i) in hariBuka.shift" :key="s.id" class="shift">
              <header>
                <span class="judul">
                  <strong>Shift {{ i + 1 }} · {{ s.kasir }}</strong>
                  <small class="redup">
                    {{ jam(s.bukaAt) }} – {{ s.tutupAt ? jam(s.tutupAt) : 'sekarang' }} ({{ durasi(s) }})<template v-if="s.tutupAt && s.tutupOleh !== s.kasir"> · ditutup {{ s.tutupOleh }}</template>
                  </small>
                </span>
                <span class="aksi">
                  <Tag v-if="!s.tutupAt" value="Berjalan" severity="info" />
                  <Tag v-else-if="tagSelisih(s)" :value="s.selisih === 0 ? 'Kas cocok' : `Selisih ${rp(s.selisih)}`" :severity="tagSelisih(s)" />
                  <Button label="Detail" icon="pi pi-eye" size="small" severity="secondary" text @click="lihat(s)" />
                </span>
              </header>
              <div class="jual">
                <span><small class="redup">Penjualan</small><strong>{{ rp(s.penjualan) }}</strong></span>
                <span><small class="redup">Bill</small><strong>{{ s.bill }}</strong></span>
              </div>
              <div class="laci">
                <div class="row"><span>Kas awal</span><span>{{ rp(s.kasAwal) }}</span></div>
                <div class="row"><span>+ Tunai masuk</span><span>{{ rp(s.tunai) }}</span></div>
                <div class="row"><span>− Pengeluaran</span><span>{{ rp(s.keluar) }}</span></div>
                <div v-if="!s.tutupAt" class="row total"><span>≈ Perkiraan di laci</span><span>{{ rp(perkiraanLaci(s)) }}</span></div>
                <template v-else>
                  <div class="row total"><span>Kas sistem</span><span>{{ s.kasSistem != null ? rp(s.kasSistem) : '—' }}</span></div>
                  <div class="row"><span>Kas dihitung</span><span>{{ s.kasHitung != null ? rp(s.kasHitung) : '—' }}</span></div>
                </template>
              </div>
            </article>
          </div>
        </section>

        <!-- baris 1: cara bayar (sempit) + pola per jam (lebar); baris 2: kategori + tenant sama lebar -->
        <div class="grafik" :class="{ satu: metodeHari.length && jamChart }">
          <section v-if="metodeHari.length" class="kartu">
            <h3><i class="pi pi-credit-card" />Metode bayar</h3>
            <div class="donat">
              <Chart type="doughnut" :data="metodeChart.data" :options="metodeChart.options" class="chart-donat" />
              <span class="tengah"><small class="redup">Total</small><strong>{{ singkat(hariBuka.penjualan) }}</strong></span>
            </div>
            <ul class="legenda">
              <li v-for="m in metodeHari" :key="m.metode">
                <i :style="{ background: m.warna }" />
                <span>{{ m.label }}</span>
                <strong>{{ rp(m.total) }}</strong>
                <small class="redup">{{ m.persen }}%</small>
              </li>
            </ul>
          </section>
          <section v-if="jamChart" class="kartu">
            <h3><i class="pi pi-chart-bar" />Penjualan per jam</h3>
            <Chart type="bar" :data="jamChart.data" :options="jamChart.options" class="chart" />
            <small v-if="tersaring" class="redup">Grafik ini mencakup seluruh hari, tidak ikut filter kasir.</small>
          </section>
        </div>
        <div v-if="kategoriChart || tenantChart" class="grafik" :class="{ dua: kategoriChart && tenantChart }">
          <section v-if="kategoriChart" class="kartu">
            <h3><i class="pi pi-tags" />Kategori terlaris</h3>
            <Chart type="bar" :data="kategoriChart.data" :options="kategoriChart.options" :style="{ height: kategoriChart.tinggi + 'px' }" />
          </section>
          <section v-if="tenantChart" class="kartu">
            <h3><i class="pi pi-shop" />Penjualan per tenant</h3>
            <Chart type="bar" :data="tenantChart.data" :options="tenantChart.options" :style="{ height: tenantChart.tinggi + 'px' }" />
          </section>
        </div>
      </div>
    </section>

    <Dialog v-model:visible="detailBuka" modal :header="detail ? `Shift #${detail.id}` : 'Shift'" :style="{ width: '32rem' }" :breakpoints="{ '600px': '96vw' }">
      <div v-if="detail" class="stack">
        <div class="row"><span>Buka</span><span>{{ tgl(detail.bukaAt) }} · {{ detail.kasir }}</span></div>
        <div class="row">
          <span>Tutup</span>
          <span v-if="detail.tutupAt">{{ tgl(detail.tutupAt) }} · {{ detail.tutupOleh }} ({{ durasi(detail) }})</span>
          <Tag v-else value="Masih berjalan" severity="info" />
        </div>
        <hr />
        <div class="row"><span>Bill lunas</span><strong>{{ detail.bill }}</strong></div>
        <div v-if="detail.billBatal" class="row"><span>Bill batal / refund</span><span>{{ detail.billBatal }}</span></div>
        <div v-for="m in detail.perMetode" :key="m.metode" class="row sub"><span class="cap">{{ m.metode }}</span><span>{{ rp(m.total) }}</span></div>
        <div class="row"><span>Penjualan</span><strong>{{ rp(detail.penjualan) }}</strong></div>
        <small v-if="detail.diskon" class="redup">Sudah dipotong diskon {{ rp(detail.diskon) }}</small>
        <hr />
        <strong>Kas laci</strong>
        <div class="row"><span>Kas awal</span><span>{{ rp(detail.kasAwal) }}</span></div>
        <div class="row"><span>+ Penjualan tunai</span><span>{{ rp(detail.penjualanTunai) }}</span></div>
        <div v-if="detail.kasbonTunai" class="row"><span>+ Cicilan kasbon tunai</span><span>{{ rp(detail.kasbonTunai) }}</span></div>
        <div class="row"><span>− Pengeluaran</span><span>{{ rp(detail.keluar) }}</span></div>
        <div v-for="e in detail.pengeluaran" :key="e.id" class="row sub">
          <span>{{ e.keterangan }} <small class="redup">· {{ labelKategori(e.kategori) }} · {{ e.oleh }}</small></span><span>{{ rp(e.jumlah) }}</span>
        </div>
        <div v-if="detail.kasSistem != null" class="row total"><span>Kas sistem</span><span>{{ rp(detail.kasSistem) }}</span></div>
        <div v-if="detail.kasHitung != null" class="row"><span>Kas dihitung</span><span>{{ rp(detail.kasHitung) }}</span></div>
        <div v-if="detail.selisih != null" class="row total">
          <span>Selisih</span><Tag :value="rp(detail.selisih)" :severity="tagSelisih(detail)" />
        </div>
        <template v-if="detail.kasbon.length">
          <hr />
          <strong>Cicilan kasbon</strong>
          <div v-for="(k, i) in detail.kasbon" :key="i" class="row sub">
            <span>{{ k.pelanggan }} <small class="redup">· {{ k.metode }} · {{ tgl(k.at) }}</small></span><span>{{ rp(k.jumlah) }}</span>
          </div>
        </template>
      </div>
      <template #footer>
        <Button label="Cetak laporan shift" icon="pi pi-print" severity="secondary" outlined :disabled="!detail" @click="cetak" />
      </template>
    </Dialog>
  </div>
</template>

<style scoped>
.gap {
  gap: 14px;
}
.stats {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 14px;
}
.box {
  padding: 14px;
}
.tanggal :deep(tbody tr) {
  cursor: pointer;
}
.pilih-tanggal {
  padding-inline: 0;
  margin-right: 8px;
}
.judul {
  display: flex;
  flex-direction: column;
  line-height: 1.3;
}
.kanan {
  margin-left: auto;
}
.hari {
  gap: 14px;
}
h3 {
  margin: 0;
  font-size: 1rem;
  display: flex;
  align-items: center;
  gap: 8px;
}
h3 .pi {
  color: var(--accent-text);
}
.kartu {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 16px;
  min-width: 0;
  border: 1px solid var(--p-content-border-color);
  border-radius: 12px;
}
.grafik {
  display: grid;
  gap: 14px;
}
.grafik.satu {
  grid-template-columns: minmax(260px, 1fr) 2fr;
}
.grafik.dua {
  grid-template-columns: 1fr 1fr;
}
@media (max-width: 900px) {
  .grafik.satu,
  .grafik.dua {
    grid-template-columns: 1fr;
  }
}
.chart {
  height: 260px;
}
.donat {
  position: relative;
  height: 180px;
}
.chart-donat {
  height: 100%;
}
/* total di lubang donat; tidak menangkap klik supaya tooltip tetap jalan */
.tengah {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  pointer-events: none;
}
.tengah strong {
  font-size: 1.15rem;
}
/* satu shift: kartu selebar panel; beberapa shift: berjajar. Isi kartu: penjualan kiri, alur laci kanan */
.daftar-shift {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 460px), 1fr));
  gap: 12px;
}
.shift {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 14px 24px;
  align-content: start; /* kartu sebaris disamakan tingginya; isi tetap rapat di atas */
  padding: 14px 16px;
  border-radius: 10px;
  background: var(--p-content-hover-background);
}
.shift header {
  grid-column: 1 / -1;
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
}
.shift .aksi {
  display: flex;
  align-items: center;
  gap: 4px;
}
.jual {
  display: flex;
  gap: 28px;
  align-items: flex-start;
}
.jual span {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.jual strong {
  font-size: 1.35rem;
}
.laci {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding-left: 24px;
  border-left: 1px dashed var(--p-content-border-color);
  font-size: 0.92rem;
}
.laci .row.total {
  padding-top: 6px;
  border-top: 1px solid var(--p-content-border-color);
}
@media (max-width: 700px) {
  .shift {
    grid-template-columns: 1fr;
  }
  .laci {
    padding: 10px 0 0;
    border-left: 0;
    border-top: 1px dashed var(--p-content-border-color);
  }
}
.legenda {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
  font-size: 0.92rem;
}
.legenda li {
  display: grid;
  grid-template-columns: 12px 1fr auto 40px;
  align-items: center;
  gap: 8px;
}
.legenda li small {
  text-align: right;
}
.legenda i {
  width: 12px;
  height: 12px;
  border-radius: 4px;
}
.filters {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 14px;
  margin-bottom: 10px;
}
.kasir {
  min-width: 200px;
}
.cek {
  display: flex;
  align-items: center;
  gap: 8px;
}
.redup {
  color: var(--p-text-muted-color);
}
.row {
  display: flex;
  justify-content: space-between;
  gap: 12px;
}
.row.sub {
  padding-left: 12px;
  font-size: 0.92rem;
}
.row.total {
  font-weight: 700;
}
.cap {
  text-transform: capitalize;
}
hr {
  border: 0;
  border-top: 1px dashed var(--p-content-border-color);
  margin: 4px 0;
  width: 100%;
}
</style>
