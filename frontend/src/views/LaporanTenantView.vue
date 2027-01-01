<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { useCari } from '@/composables/useCari'
import { useConfirm } from 'primevue/useconfirm'
import { useToast } from 'primevue/usetoast'
import { del, errMsg, get, post } from '@/api/http'
import { useRun } from '@/composables/useRun'
import { konfirmasi } from '@/utils/confirm'
import { hari, labelKomisi, rp, tgl, ymd } from '@/utils/format'
import { cetakRekapTenant } from '@/utils/cetak'
import { usePengaturanStore } from '@/stores/pengaturan'
import { useAuthStore } from '@/stores/auth'

const STATUS = {
  belum: { label: 'Belum closing', severity: 'secondary' },
  closing: { label: 'Closing', severity: 'info' },
  disetor: { label: 'Disetor', severity: 'success' },
  berubah: { label: 'Berubah setelah closing', severity: 'danger' },
  sendiri: { label: 'Tanpa closing', severity: 'secondary' },
}
const PRESET = [
  { label: 'Hari ini', range: () => [hari(), hari()] },
  { label: 'Kemarin', range: () => [hari(-1), hari(-1)] },
  { label: '7 hari', range: () => [hari(-6), hari()] },
  { label: 'Bulan ini', range: () => [new Date(new Date().getFullYear(), new Date().getMonth(), 1), hari()] },
]

const confirm = useConfirm()
const toast = useToast()
const run = useRun()

const tab = ref('harian')
const rentang = ref([hari(-6), hari()])
const tenant = ref([])
const filterTenant = ref(null)
const harian = ref({ baris: [] })
const tenantId = ref(null)
const detail = ref(null)

const tanggalIndo = (s) => s.split('-').reverse().join('/')
const query = () => {
  const [dari, sampai] = rentang.value
  return dari ? { dari: ymd(dari), sampai: ymd(sampai || dari) } : null
}

const baris = computed(() => harian.value.baris.filter((b) => !filterTenant.value || b.tenantId === filterTenant.value))
// baris tanpa penjualan hanya ada untuk closing dengan talangan; "Closing semua" tidak menalangi, jadi tidak dihitung
const bisaClosing = (b) => b.status === 'belum' && b.transaksi > 0
const belum = computed(() => baris.value.filter(bisaClosing))
const tertunda = computed(() =>
  (harian.value.tertunda ?? [])
    .filter((t) => !filterTenant.value || t.tenantId === filterTenant.value)
    .map((t) => ({ ...t, nama: tenant.value.find((x) => x.id === t.tenantId)?.nama ?? '—' })),
)
const tertundaTotal = computed(() => tertunda.value.reduce((s, t) => ({ bill: s.bill + t.bill, nilai: s.nilai + t.nilai }), { bill: 0, nilai: 0 }))
// bill belum bayar ditampilkan di baris tenantnya pada tanggal terakhir rentang (tempat closing talangan)
const tertundaDi = (b) => (b.tanggal === harian.value.sampai ? harian.value.tertunda?.find((t) => t.tenantId === b.tenantId) : null)

// ---- tampilan per tanggal (saat semua tenant) ----
const perTanggal = computed(() => !filterTenant.value)
const ringkas = computed(() => {
  const m = {}
  for (const b of harian.value.baris) {
    const r = (m[b.tanggal] ??= { kotor: 0, komisi: 0, setor: 0, belum: [], tungguSetor: 0 })
    r.kotor += b.kotor
    r.komisi += b.komisi
    r.setor += b.setor
    if (bisaClosing(b)) r.belum.push(b)
    if ((b.status === 'closing' || b.status === 'berubah') && !b.milikSendiri) r.tungguSetor++
  }
  return m
})
const grupBuka = ref([])
// tanggal yang masih ada pekerjaan terbuka; bila semua beres, buka tanggal terbaru
function bukaDefault() {
  const tgl = Object.keys(ringkas.value).sort().reverse()
  const kerja = tgl.filter((t) => ringkas.value[t].belum.length || ringkas.value[t].tungguSetor)
  grupBuka.value = kerja.length ? kerja : tgl.slice(0, 1)
}
const toggleGrup = (t) => (grupBuka.value = grupBuka.value.includes(t) ? grupBuka.value.filter((x) => x !== t) : [...grupBuka.value, t])
// satu tenant dipilih: satu tabel datar (untuk setor periode); semua tenant: satu kartu per tanggal (data sudah urut tanggal terbaru)
const kelompok = computed(() => {
  if (!perTanggal.value) return [{ tanggal: null, baris: barisTampil.value }]
  const m = new Map()
  for (const b of barisTampil.value) {
    if (!m.has(b.tanggal)) m.set(b.tanggal, [])
    m.get(b.tanggal).push(b)
  }
  return [...m].map(([tanggal, baris]) => ({ tanggal, baris }))
})
const namaHari =(s) => new Date(s).toLocaleDateString('id-ID', { weekday: 'long' })
const tanggalPanjang = (s) => new Date(s).toLocaleDateString('id-ID', { day: 'numeric', month: 'long', year: 'numeric' })
// closing dan cetak berlaku per tenant per hari, jadi tombol di Detail hanya aktif bila rentangnya satu tanggal
const hariDetail = computed(() => {
  const [dari, sampai] = rentang.value
  return dari && (!sampai || ymd(dari) === ymd(sampai)) ? ymd(dari) : null
})
const barisDetail = computed(() =>
  hariDetail.value ? (harian.value.baris.find((b) => b.tenantId === tenantId.value && b.tanggal === hariDetail.value) ?? null) : null,
)
// ---- setor periode (mis. mingguan): satu struk dan satu kali tandai disetor untuk banyak hari ----
const peng = usePengaturanStore()
const auth = useAuthStore()
const tenantPilih = computed(() => tenant.value.find((t) => t.id === filterTenant.value) ?? null)
const multiHari = computed(() => {
  const [dari, sampai] = rentang.value
  return !!(dari && sampai && ymd(dari) !== ymd(sampai))
})
const barisPeriode = computed(() => (filterTenant.value ? [...baris.value].sort((a, b) => a.tanggal.localeCompare(b.tanggal)) : []))
// sama dengan yang ditandai server: semua closing belum disetor, termasuk yang berubah sesudah closing (angka saat closing)
const siapSetor = computed(() => barisPeriode.value.filter((b) => b.closingId && !b.disetorAt && !b.milikSendiri))
const belumPeriode = computed(() => barisPeriode.value.filter((b) => b.status === 'belum').length)

const cetakRekap = () =>
  run(async () => {
    const [dari, sampai] = rentang.value
    const t = tenantPilih.value
    const antre = await cetakRekapTenant(
      {
        tenant: t.nama,
        dari: ymd(dari),
        sampai: ymd(sampai),
        milikSendiri: !!t.milikSendiri,
        komisiPersen: t.komisiPersen,
        komisiPerMenu: !!t.komisiPerMenu,
        hari: barisPeriode.value.map((b) => ({
          tanggal: b.tanggal, transaksi: b.transaksi, kotor: b.kotor, diskon: b.diskon, komisi: b.komisi, setor: b.setor, status: b.status,
        })),
      },
      peng.settings,
    )
    if (antre) toast.add({ severity: 'success', summary: 'Rekap dikirim ke printer kasir', life: 2500 })
  })

// konfirmasi setor: nilai yang disetor dan sumber uangnya (bawaan dari laci)
const minta = ref(null)
const mintaBuka = ref(false)
const dariLaci = ref(true)
const mengirim = ref(false)

function mintaSetor(data) {
  minta.value = data
  dariLaci.value = true
  mintaBuka.value = true
}

async function kirimSetor() {
  mengirim.value = true
  await run(async () => {
    await minta.value.kirim(!dariLaci.value)
    mintaBuka.value = false
  }, 'Ditandai sudah disetor')
  mengirim.value = false
}

function setorPeriode() {
  const [dari, sampai] = rentang.value
  const sisa = belumPeriode.value ? ` ${belumPeriode.value} hari yang belum di-closing tidak ikut; closing dulu bila ingin dimasukkan.` : ''
  mintaSetor({
    pesan: `${siapSetor.value.length} hari closing ${tenantPilih.value.nama} (${tanggalIndo(ymd(dari))} - ${tanggalIndo(ymd(sampai))}) ditandai sudah disetor.${sisa}`,
    jumlah: siapSetor.value.reduce((s, b) => s + b.setor, 0),
    kirim: async (luarLaci) => {
      await post('/closing/setor-periode', { tenantId: filterTenant.value, dari: ymd(dari), sampai: ymd(sampai), luarLaci })
      await muatHarian()
    },
  })
}

const tertundaBill = computed(() => harian.value.tertunda?.find((t) => t.tenantId === bill.value?.tenantId) ?? null)
const total = computed(() => ({
  kotor: baris.value.reduce((s, b) => s + b.kotor, 0),
  komisi: baris.value.reduce((s, b) => s + b.komisi, 0),
  setor: baris.value.reduce((s, b) => s + b.setor, 0),
}))

async function muatHarian() {
  const params = query()
  if (params) harian.value = await get('/laporan/tenant/harian', { params })
}

async function muatDetail() {
  const params = query()
  detail.value = params && tenantId.value ? await get('/laporan/tenant/detail', { params: { ...params, tenantId: tenantId.value } }) : null
}

const kecepatan = ref({ baris: [], menu: [], macet: [], batas: 10 })
const batas = ref(10)
async function muatKecepatan() {
  const params = query()
  if (params) kecepatan.value = await get('/laporan/tenant/kecepatan', { params: { ...params, batas: batas.value } })
}
const menit = (n) => (n < 1 ? '<1 mnt' : `${Math.round(n)} mnt`)
const namaStatus = { open: 'Masih terbuka', lunas: 'Sudah dibayar', gantung: 'Digantung', kabur: 'Kabur' }

const muat = () => run(() => Promise.all([muatHarian().then(bukaDefault), muatDetail(), muatKecepatan()]))

watch(rentang, (r) => r[1] !== null && muat())
watch(tenantId, () => run(muatDetail))
watch(batas, () => run(muatKecepatan))

const bill = ref(null)
const billBuka = ref(false)

// ambil barisnya lagi dari data terbaru supaya bill menampilkan status, siapa, dan waktu yang sudah diperbarui
function bukaBill(b) {
  bill.value = harian.value.baris.find((x) => x.tenantId === b.tenantId && x.tanggal === b.tanggal) ?? b
  billBuka.value = true
}

const pilihBill = ref({ baris: null, bills: [] })
const pilihBuka = ref(false)

async function kirimClosing(b, pesananIds) {
  await post('/closing', { tenantId: b.tenantId, tanggal: b.tanggal, pesananIds })
  await muatHarian()
  bukaBill(b)
}

// bila ada bill belum dibayar, owner memilih mana yang ikut ditalangi; bila tidak ada, langsung closing
const closing = (b) =>
  run(async () => {
    const bills = await get('/laporan/tenant/belum-bayar', { params: { tenantId: b.tenantId } })
    if (!bills.length) return kirimClosing(b, [])
    pilihBill.value = { baris: b, bills }
    pilihBuka.value = true
  })

const submitPilihan = (ids) =>
  run(async () => {
    await kirimClosing(pilihBill.value.baris, ids)
    pilihBuka.value = false
  }, 'Closing berhasil')

function setor(b) {
  billBuka.value = false
  mintaSetor({
    pesan: `Closing ${b.nama} tanggal ${tanggalIndo(b.tanggal)} ditandai sudah disetor.`,
    jumlah: b.setor,
    kirim: async (luarLaci) => {
      await post(`/closing/${b.closingId}/setor`, { luarLaci })
      await muatHarian()
      bukaBill(b)
    },
  })
}

function batalClosing(b) {
  konfirmasi(confirm, {
    header: 'Batalkan closing?',
    message: `Closing ${b.nama} tanggal ${tanggalIndo(b.tanggal)} dibatalkan dan angkanya dihitung ulang. Closing yang sudah disetor tidak bisa dibatalkan.`,
    label: 'Batalkan closing',
    accept: () =>
      run(async () => {
        await del(`/closing/${b.closingId}`)
        await muatHarian()
      }, 'Closing dibatalkan'),
  })
}

function closingSemua(daftar) {
  konfirmasi(confirm, {
    header: 'Closing semua?',
    message: `${daftar.length} penjualan tenant yang belum di-closing akan ditutup. Bill yang belum dibayar pelanggan tidak ikut (tidak ditalangi) dan masuk closing saat dibayar. Untuk menalangi, pakai tombol Closing di barisnya.`,
    label: 'Closing semua',
    accept: async () => {
      let berhasil = 0
      const gagal = []
      for (const b of daftar) {
        try {
          await post('/closing', { tenantId: b.tenantId, tanggal: b.tanggal })
          berhasil++
        } catch (e) {
          gagal.push(`${b.nama} ${tanggalIndo(b.tanggal)}: ${errMsg(e)}`)
        }
      }
      await run(muatHarian)
      toast.add({
        severity: gagal.length ? 'warn' : 'success',
        summary: `${berhasil} closing berhasil${gagal.length ? `, ${gagal.length} dilewati` : ''}`,
        detail: gagal.join('\n'),
        life: 8000,
      })
    },
  })
}

onMounted(async () => {
  await run(async () => {
    tenant.value = await get('/tenant')
    await muatHarian()
    bukaDefault()
  })
  tenantId.value = tenant.value[0]?.id ?? null
})
const { cari: cariBaris, hasil: barisTampil } = useCari(baris, 'nama', 'tanggal')
</script>

<template>
  <div class="stack gap">
    <PageHeader icon="pi pi-shop" title="Laporan Tenant" subtitle="Penjualan harian, closing, dan detail per menu">
      <button v-for="p in PRESET" :key="p.label" class="pill" @click="rentang = p.range()">{{ p.label }}</button>
      <DatePicker v-model="rentang" selection-mode="range" date-format="dd/mm/yy" :manual-input="false" show-icon placeholder="Pilih tanggal" />
    </PageHeader>

    <Tabs v-model:value="tab">
      <TabList>
        <Tab value="harian">Harian dan closing</Tab>
        <Tab value="rekap">Rekap & Excel</Tab>
        <Tab value="detail">Detail penjualan</Tab>
        <Tab value="kecepatan">Kecepatan</Tab>
      </TabList>
      <TabPanels>
        <TabPanel value="harian">
          <div class="stack gap">
            <Message v-if="tertunda.length" severity="warn" size="small">
              <strong>{{ tertundaTotal.bill }} bill ≈ {{ rp(tertundaTotal.nilai) }}</strong> belum dibayar pelanggan, jadi belum masuk penjualan.
              Nilainya ikut closing pada hari bill itu dibayar. Rinciannya ada di baris tenant tanggal {{ tanggalIndo(harian.sampai) }}.
            </Message>

            <div class="stats">
              <StatCard icon="pi pi-wallet" label="Penjualan tenant" :value="rp(total.kotor)" />
              <StatCard icon="pi pi-percentage" label="Pendapatan pemilik tempat" :value="rp(total.komisi)" />
              <StatCard icon="pi pi-send" label="Setor ke tenant" :value="rp(total.setor)" />
            </div>

            <section class="panel box">
              <div class="bar">
                <Select
                  v-model="filterTenant"
                  :options="tenant"
                  option-label="nama"
                  option-value="id"
                  placeholder="Semua tenant"
                  show-clear
                  class="pilih"
                />
                <Button
                  v-if="!perTanggal"
                  :label="`Closing semua (${belum.length})`"
                  icon="pi pi-lock"
                  :disabled="!belum.length"
                  class="kanan"
                  @click="closingSemua(belum)"
                />
              </div>

              <div v-if="tenantPilih && multiHari && barisPeriode.length" class="periode">
                <span>
                  <strong>Setor periode {{ tenantPilih.nama }}</strong>
                  <small class="redup">
                    {{ barisPeriode.length }} hari<template v-if="belumPeriode"> · {{ belumPeriode }} belum di-closing</template><template v-if="!tenantPilih.milikSendiri"> · {{ siapSetor.length }} siap disetor</template>
                  </small>
                </span>
                <span class="kanan">
                  <Button :label="tenantPilih.milikSendiri ? 'Cetak rekap pendapatan' : 'Cetak rekap periode'" icon="pi pi-print" severity="secondary" outlined @click="cetakRekap" />
                  <Button v-if="!tenantPilih.milikSendiri" :label="`Tandai disetor (${siapSetor.length} hari)`" icon="pi pi-check" :disabled="!siapSetor.length" @click="setorPeriode" />
                </span>
              </div>
              <small v-else-if="tenantPilih && !multiHari" class="redup">Untuk setor mingguan: pilih rentang beberapa hari (mis. 7 hari) agar muncul tombol rekap dan tandai disetor sekaligus.</small>

              <CariInput v-model="cariBaris" placeholder="Cari tenant atau tanggal (YYYY-MM-DD)…" />
              <!-- semua tenant: dikelompokkan per tanggal; satu tenant: datar per tanggal untuk setor periode -->
              <span v-if="perTanggal && !kelompok.length" class="redup">Belum ada penjualan tenant pada rentang ini</span>
              <div v-for="g in kelompok" :key="g.tanggal ?? 'semua'" :class="g.tanggal && ['hari', { buka: grupBuka.includes(g.tanggal) }]">
                <div v-if="g.tanggal" class="kepala">
                  <button type="button" class="buka-tutup" :aria-expanded="grupBuka.includes(g.tanggal)" @click="toggleGrup(g.tanggal)">
                    <i class="pi pi-chevron-right panah" />
                    <span class="tgl">
                      <strong>{{ namaHari(g.tanggal) }}</strong>
                      <small class="redup">{{ tanggalPanjang(g.tanggal) }}</small>
                    </span>
                    <span class="angka"><small>Penjualan</small>{{ rp(ringkas[g.tanggal].kotor) }}</span>
                    <span class="angka"><small>Pendapatan tempat</small>{{ rp(ringkas[g.tanggal].komisi) }}</span>
                    <span class="angka"><small>Setor ke tenant</small><strong>{{ rp(ringkas[g.tanggal].setor) }}</strong></span>
                  </button>
                  <span class="status">
                    <Tag v-if="ringkas[g.tanggal].belum.length" :value="`${ringkas[g.tanggal].belum.length} belum closing`" severity="warn" />
                    <Tag v-if="ringkas[g.tanggal].tungguSetor" :value="`${ringkas[g.tanggal].tungguSetor} belum disetor`" severity="info" />
                    <Tag v-if="!ringkas[g.tanggal].belum.length && !ringkas[g.tanggal].tungguSetor" value="Beres" severity="success" icon="pi pi-check" />
                    <Button
                      v-if="ringkas[g.tanggal].belum.length"
                      :label="`Closing semua (${ringkas[g.tanggal].belum.length})`"
                      icon="pi pi-lock"
                      size="small"
                      @click="closingSemua(ringkas[g.tanggal].belum)"
                    />
                  </span>
                </div>
                <div class="isi">
                  <div>
              <DataTable
                :value="g.baris"
                size="small"
                :paginator="!g.tanggal"
                :rows="20"
                :always-show-paginator="false"
                table-style="table-layout: fixed; min-width: 1000px"
                :row-class="(b) => (!b.transaksi && !b.closingId ? 'kosong' : '')"
                empty-message="Belum ada penjualan tenant pada rentang ini"
              >
                <Column v-if="!g.tanggal" header="Tanggal" header-style="width: 9%"><template #body="{ data: b }">{{ tanggalIndo(b.tanggal) }}</template></Column>
                <Column header="Tenant" header-style="width: 21%">
                  <template #body="{ data: b }">
                    {{ b.nama }}
                    <small v-if="tertundaDi(b)" class="tunda"><br />⏳ {{ tertundaDi(b).bill }} bill belum bayar ≈ {{ rp(tertundaDi(b).nilai) }}</small>
                  </template>
                </Column>
                <Column field="transaksi" header="Bill" header-style="width: 6%" />
                <Column header="Penjualan" header-style="width: 11%"><template #body="{ data: b }">{{ rp(b.kotor) }}</template></Column>
                <Column header="Diskon" header-style="width: 9%"><template #body="{ data: b }">{{ rp(b.diskon) }}</template></Column>
                <Column header="Komisi" header-style="width: 14%">
                  <template #body="{ data: b }">
                    <small v-if="b.milikSendiri" class="redup">milik sendiri</small>
                    <template v-else>{{ rp(b.komisi) }} <small class="redup">({{ labelKomisi(b) }})</small></template>
                  </template>
                </Column>
                <Column header="Setor ke tenant" header-style="width: 12%">
                  <template #body="{ data: b }">
                    <span v-if="b.milikSendiri" class="redup">—</span>
                    <strong v-else>{{ rp(b.setor) }}</strong>
                  </template>
                </Column>
                <Column header="Status" header-style="width: 12%">
                  <template #body="{ data: b }">
                    <Tag :value="STATUS[b.status].label" :severity="STATUS[b.status].severity" />
                    <small v-if="b.disetorAt" class="redup"><br />{{ tgl(b.disetorAt) }}</small>
                  </template>
                </Column>
                <Column header-style="width: 15%">
                  <template #body="{ data: b }">
                    <Button
                      icon="pi pi-list"
                      size="small"
                      text
                      severity="secondary"
                      aria-label="Lihat transaksi"
                      title="Lihat transaksi hari ini"
                      @click="$router.push({ path: '/riwayat', query: { tenant: b.tenantId, tanggal: b.tanggal } })"
                    />
                    <!-- dapur sendiri: tidak ada setoran, cukup rekap harian yang bisa dicetak -->
                    <Button v-if="b.status === 'sendiri'" label="Rekap" size="small" icon="pi pi-print" severity="secondary" outlined @click="bukaBill(b)" />
                    <Button v-else-if="b.status === 'belum'" label="Closing" size="small" icon="pi pi-lock" @click="closing(b)" />
                    <template v-else>
                      <Button icon="pi pi-file" size="small" text severity="secondary" aria-label="Lihat bill closing" @click="bukaBill(b)" />
                      <Button v-if="b.status === 'closing' && !b.milikSendiri" label="Tandai disetor" size="small" outlined @click="setor(b)" />
                      <Button
                        v-if="b.status !== 'disetor' && auth.isOwner"
                        icon="pi pi-undo"
                        size="small"
                        text
                        severity="secondary"
                        aria-label="Batalkan closing"
                        @click="batalClosing(b)"
                      />
                    </template>
                  </template>
                </Column>
              </DataTable>
                  </div>
                </div>
              </div>

              <small class="redup">
                Tanggal mengikuti hari kerja, yaitu tanggal shift dibuka, jadi shift yang melewati tengah malam tetap satu hari.
                Closing bisa dilakukan kapan saja, tidak menunggu shift kasir ditutup. Closing membekukan angka tenant pada satu tanggal dan menghitung bill yang sudah lunas, ditambah bill belum dibayar yang kamu pilih untuk ditalangi. Statusnya berubah menjadi "Berubah setelah closing" bila ada transaksi yang masuk
                sesudahnya. Komisi dihitung dari penjualan setelah diskon, dengan diskon bill dibagi menurut nilai item tiap tenant.
              </small>
            </section>
          </div>
        </TabPanel>

        <TabPanel value="rekap">
          <RekapTenant v-model:rentang="rentang" :harian="harian" :tenant="tenant" :status="STATUS" />
        </TabPanel>

        <TabPanel value="detail">
          <div class="stack gap">
            <Select
              v-model="tenantId"
              :options="tenant"
              option-label="nama"
              option-value="id"
              placeholder="Pilih tenant"
              class="pilih"
            />

            <template v-if="detail">
              <div class="stats">
                <StatCard icon="pi pi-shopping-bag" label="Porsi terjual" :value="String(detail.qty)" />
                <StatCard icon="pi pi-wallet" label="Nilai penjualan" :value="rp(detail.nilai)" />
                <StatCard icon="pi pi-times-circle" label="Porsi dibatalkan" :value="String(detail.batalQty)" />
                <StatCard icon="pi pi-ban" label="Nilai dibatalkan" :value="rp(detail.batalNilai)" />
              </div>

              <section class="panel box">
                <h3>Penjualan per menu</h3>
                <DataTable paginator :rows="10" :rows-per-page-options="[10, 25, 50]" :always-show-paginator="false" :value="detail.menu" size="small" empty-message="Belum ada penjualan">
                  <Column field="nama" header="Menu" />
                  <Column field="qty" header="Terjual" />
                  <Column header="Nilai"><template #body="{ data: m }">{{ rp(m.nilai) }}</template></Column>
                  <Column header="Dibatalkan">
                    <template #body="{ data: m }">
                      <Tag v-if="m.batalQty" :value="String(m.batalQty)" severity="danger" />
                      <span v-else class="redup">—</span>
                    </template>
                  </Column>
                  <Column header="Nilai batal"><template #body="{ data: m }">{{ m.batalNilai ? rp(m.batalNilai) : '—' }}</template></Column>
                </DataTable>
              </section>

              <section class="panel box">
                <h3>Pembatalan</h3>
                <DataTable paginator :rows="10" :rows-per-page-options="[10, 25, 50]" :always-show-paginator="false" :value="detail.batal" size="small" empty-message="Tidak ada pembatalan pada rentang ini">
                  <Column header="Waktu"><template #body="{ data: b }">{{ tgl(b.at) }}</template></Column>
                  <Column header="Bill"><template #body="{ data: b }">#{{ b.pesananId }}</template></Column>
                  <Column header="Menu">
                    <template #body="{ data: b }">{{ b.nama }}<small v-if="b.opsi" class="redup"> · {{ b.opsi }}</small></template>
                  </Column>
                  <Column field="qty" header="Jumlah" />
                  <Column header="Nilai"><template #body="{ data: b }">{{ rp(b.nilai) }}</template></Column>
                  <Column field="alasan" header="Alasan" />
                  <Column field="oleh" header="Oleh" />
                  <Column header="Keterangan">
                    <template #body="{ data: b }">
                      <Tag v-if="b.sudahDibuat" value="Sudah dibuat" severity="warn" class="tag" />
                      <Tag v-else-if="b.sudahDikirim" value="Sudah dikirim" severity="secondary" class="tag" />
                    </template>
                  </Column>
                </DataTable>
              </section>

              <section class="panel box aksi-detail">
                <template v-if="!hariDetail">
                  <span class="redup">Closing dan cetak dilakukan per hari. Pilih satu tanggal (mis. "Hari ini" atau "Kemarin") untuk menampilkan tombolnya.</span>
                </template>
                <template v-else-if="!barisDetail">
                  <span class="redup">Tidak ada penjualan tenant ini pada {{ tanggalIndo(hariDetail) }}.</span>
                </template>
                <template v-else>
                  <span>
                    <strong>{{ tanggalIndo(barisDetail.tanggal) }}</strong>
                    <Tag :value="STATUS[barisDetail.status].label" :severity="STATUS[barisDetail.status].severity" class="tag" />
                  </span>
                  <span class="kanan">
                    <Button v-if="barisDetail.status === 'sendiri'" label="Lihat & cetak rekap" icon="pi pi-print" @click="bukaBill(barisDetail)" />
                    <Button v-else-if="barisDetail.status === 'belum'" label="Closing" icon="pi pi-lock" @click="closing(barisDetail)" />
                    <template v-else>
                      <Button label="Lihat & cetak bill closing" icon="pi pi-print" severity="secondary" outlined @click="bukaBill(barisDetail)" />
                      <Button v-if="barisDetail.status === 'closing'" label="Tandai disetor" icon="pi pi-check" @click="setor(barisDetail)" />
                    </template>
                  </span>
                </template>
              </section>
            </template>
          </div>
        </TabPanel>
        <TabPanel value="kecepatan">
          <div class="stack gap">
            <Message severity="info" size="small">
              Lama = dari tiket dikirim ke tenant sampai ditandai sampai/selesai oleh staf atau tenant. Item yang tidak pernah ditandai dihitung telat
              bila sudah lewat batas, jadi cek kolom "Ditandai" untuk tahu seberapa lengkap datanya.
            </Message>
            <section class="panel box">
              <div class="bar">
                <label>Telat bila lebih dari <InputNumber v-model="batas" :min="1" :max="240" suffix=" menit" show-buttons button-layout="horizontal" :allow-empty="false" /></label>
              </div>
              <DataTable :value="kecepatan.baris" size="small" empty-message="Belum ada pesanan terkirim pada rentang ini">
                <Column field="nama" header="Tenant" />
                <Column field="item" header="Item" />
                <Column header="Ditandai"><template #body="{ data: b }">{{ b.ditandai }} <small class="redup">({{ Math.round((b.ditandai / b.item) * 100) }}%)</small></template></Column>
                <Column header="Rata-rata"><template #body="{ data: b }">{{ b.ditandai ? menit(b.rataMenit) : '—' }}</template></Column>
                <Column header="Terlama"><template #body="{ data: b }">{{ b.ditandai ? menit(b.terlamaMenit) : '—' }}</template></Column>
                <Column header="Telat">
                  <template #body="{ data: b }">
                    <Tag v-if="b.telat" :value="`${b.telat} item`" severity="danger" />
                    <span v-else class="redup">0</span>
                  </template>
                </Column>
              </DataTable>
            </section>
            <section class="panel box">
              <h3>Per menu <small class="redup">(terlama di atas)</small></h3>
              <DataTable paginator :rows="10" :always-show-paginator="false" :value="kecepatan.menu" size="small" empty-message="Belum ada data">
                <Column field="nama" header="Menu" />
                <Column field="tenant" header="Tenant" />
                <Column field="item" header="Porsi" />
                <Column header="Rata-rata"><template #body="{ data: m }">{{ m.ditandai ? menit(m.rataMenit) : '—' }}</template></Column>
                <Column header="Terlama"><template #body="{ data: m }">{{ m.ditandai ? menit(m.terlamaMenit) : '—' }}</template></Column>
                <Column header="Ditandai"><template #body="{ data: m }">{{ m.ditandai }}/{{ m.item }}</template></Column>
                <Column header="Telat">
                  <template #body="{ data: m }">
                    <Tag v-if="m.telat" :value="String(m.telat)" severity="danger" />
                    <span v-else class="redup">0</span>
                  </template>
                </Column>
              </DataTable>
            </section>
            <section class="panel box">
              <h3>Belum ditandai sampai (lewat {{ kecepatan.batas }} menit)</h3>
              <DataTable paginator :rows="10" :always-show-paginator="false" :value="kecepatan.macet" size="small" empty-message="Tidak ada">
                <Column header="Dikirim"><template #body="{ data: m }">{{ tgl(m.dikirimAt) }}</template></Column>
                <Column field="tenant" header="Tenant" />
                <Column header="Meja"><template #body="{ data: m }">{{ m.mejaNama || m.atasNama || '—' }} <small class="redup">#{{ m.pesananId }}</small></template></Column>
                <Column header="Item"><template #body="{ data: m }">{{ m.qty }}× {{ m.nama }}</template></Column>
                <Column header="Bill"><template #body="{ data: m }">{{ namaStatus[m.status] ?? m.status }}</template></Column>
              </DataTable>
            </section>
          </div>
        </TabPanel>
      </TabPanels>
    </Tabs>

    <ClosingDialog v-model:visible="pilihBuka" :baris="pilihBill.baris" :bills="pilihBill.bills" @submit="submitPilihan" />
    <BillClosingDialog v-model:visible="billBuka" :baris="bill" :tertunda="bill?.milikSendiri ? null : tertundaBill" />
    <Dialog v-model:visible="mintaBuka" modal header="Tandai disetor?" :style="{ width: '28rem' }" :breakpoints="{ '600px': '96vw' }">
      <div v-if="minta" class="stack">
        <span>{{ minta.pesan }}</span>
        <strong>Setor ke tenant: {{ rp(minta.jumlah) }}</strong>
        <label class="laci"><Checkbox v-model="dariLaci" input-id="dari-laci" binary /><span>Uang diambil dari laci</span></label>
        <small class="redup">{{ dariLaci ? 'Dicatat sebagai kas keluar di shift yang sedang buka.' : 'Tidak mengurangi uang laci (transfer atau uang pemilik).' }}</small>
      </div>
      <template #footer>
        <Button label="Batal" severity="secondary" text @click="mintaBuka = false" />
        <Button label="Tandai disetor" icon="pi pi-check" :loading="mengirim" @click="kirimSetor" />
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
  grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
  gap: 14px;
}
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
h3 {
  margin: 0;
}
.redup {
  color: var(--p-text-muted-color);
}
.tag {
  margin-right: 4px;
}
.hari {
  border: 1px solid var(--p-content-border-color);
  border-radius: 12px;
  overflow: hidden;
}
.kepala {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px;
  padding: 12px 16px;
  background: var(--p-content-hover-background);
}
.buka-tutup {
  all: unset;
  flex: 1;
  min-width: 0;
  display: grid;
  grid-template-columns: 14px 170px repeat(3, minmax(110px, 170px));
  align-items: center;
  gap: 16px;
  cursor: pointer;
}
.buka-tutup:focus-visible {
  outline: 2px solid var(--p-primary-color);
  outline-offset: 4px;
  border-radius: 6px;
}
.panah {
  font-size: 0.75rem;
  color: var(--p-text-muted-color);
  transition: transform 0.2s ease;
}
.buka .panah {
  transform: rotate(90deg);
}
.tgl,
.angka {
  display: flex;
  flex-direction: column;
  line-height: 1.35;
}
.angka small {
  color: var(--p-text-muted-color);
  font-size: 0.75rem;
}
.status {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin-left: auto;
}
/* buka-tutup beranimasi: tinggi isi bergeser dari 0 ke tinggi aslinya */
.hari .isi {
  display: grid;
  grid-template-rows: 0fr;
  transition: grid-template-rows 0.25s ease;
}
.hari.buka .isi {
  grid-template-rows: 1fr;
}
.hari .isi > div {
  min-height: 0;
  overflow: hidden;
}
@media (max-width: 900px) {
  .buka-tutup {
    grid-template-columns: 14px repeat(3, minmax(0, 1fr));
  }
  .panah {
    grid-row: span 2;
  }
  .tgl {
    grid-column: 2 / -1;
  }
  .status {
    margin-left: 0;
  }
}
.tunda {
  color: var(--p-orange-600);
}
:deep(.kosong) {
  opacity: 0.6;
}
.laci {
  display: flex;
  align-items: center;
  gap: 8px;
}
.aksi-detail {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
}
.aksi-detail .kanan {
  margin-left: auto;
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.periode {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
  padding: 10px 12px;
  margin: 8px 0;
  border: 1px dashed var(--p-content-border-color);
  border-radius: 10px;
}
.periode small {
  display: block;
}
.periode .kanan {
  margin-left: auto;
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
