<script setup>
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useCari } from '@/composables/useCari'
import { useConfirm } from 'primevue/useconfirm'
import { useToast } from 'primevue/usetoast'
import { del, get, post, put } from '@/api/http'
import { onEvent } from '@/composables/useEvents'
import { useRun } from '@/composables/useRun'
import { useAuthStore } from '@/stores/auth'
import { konfirmasi } from '@/utils/confirm'
import { hari, tgl, ymd } from '@/utils/format'
import { bisaCetakLangsung, cetakLangsung, escposTiket } from '@/utils/escpos'
import { load, remove, save } from '@/utils/storage'

const LEBAR = [
  { label: '58 mm', value: 58 },
  { label: '80 mm', value: 80 },
]
const STATUS = {
  antri: { label: 'Menunggu', severity: 'warn' },
  selesai: { label: 'Tercetak', severity: 'success' },
  kedaluwarsa: { label: 'Kedaluwarsa', severity: 'secondary' },
  diabaikan: { label: 'Diabaikan', severity: 'secondary' },
}

const JENIS = [
  { label: 'Semua jenis', value: '' },
  { label: 'Dapur / tenant', value: 'dapur' },
  { label: 'Struk & bill', value: 'struk' },
  { label: 'Batal', value: 'batal' },
  { label: 'Closing / rekap', value: 'closing' },
  { label: 'Tes', value: 'tes' },
]
const STATUS_FILTER = [
  { label: 'Semua status', value: '' },
  { label: 'Tercetak', value: 'selesai' },
  { label: 'Menunggu', value: 'antri' },
  { label: 'Kedaluwarsa', value: 'kedaluwarsa' },
  { label: 'Diabaikan', value: 'diabaikan' },
  { label: 'Pernah error', value: 'galat' },
]
const MAKS_RIWAYAT = 1000 // sama dengan batas server (maksRiwayatCetak)

const confirm = useConfirm()
const toast = useToast()
const run = useRun()
const auth = useAuthStore()

const printer = ref([])
// printer kasir khusus perangkat ini (disimpan di browser ini saja); kosong = pakai printer kasir umum dari Pengaturan
const printerLokal = ref(load('printerKasirLokal', null))
watch(printerLokal, (v) => (v ? save('printerKasirLokal', v) : remove('printerKasirLokal')))
const riwayat = ref([])
const status = ref({ stasiunAktif: false })
const form = ref(null)
const token = ref('')

// ada hanya di aplikasi Android (mobile/.../MainActivity.java)
const hp = window.StasiunAndroid
const hpStatus = ref(null)
const muatHp = () => hp && (hpStatus.value = JSON.parse(hp.status()))

const filter = ref({ rentang: [hari(), hari()], jenis: '', printer: null, status: '', q: '' })
function urlRiwayat() {
  const { rentang, jenis, printer: pid, status: st, q } = filter.value
  const p = new URLSearchParams({ dari: ymd(rentang[0]), sampai: ymd(rentang[1] ?? rentang[0]), jenis, printer: pid ?? 0, status: st, q: q.trim() })
  return `/cetak/riwayat?${p}`
}
const muatRiwayat = async () => (riwayat.value = await get(urlRiwayat()))
let jeda
watch(
  filter,
  (f) => {
    if (!f.rentang?.[0] || f.rentang[1] === null) return // rentang baru dipilih separuh
    clearTimeout(jeda)
    jeda = setTimeout(() => run(muatRiwayat), 300) // ketikan pencarian tidak memicu banyak permintaan
  },
  { deep: true },
)

async function muat() {
  muatHp()
  ;[printer.value, riwayat.value, status.value] = await Promise.all([get('/printer'), get(urlRiwayat()), get('/cetak/status')])
}

function jadikanStasiun() {
  konfirmasi(confirm, {
    header: 'Jadikan perangkat ini stasiun cetak?',
    message: 'HP/tablet ini akan mencetak semua tiket ke printer di jaringan. Stasiun lain yang memakai token lama berhenti.',
    accept: () =>
      run(async () => {
        hp.simpan(location.origin, (await post('/stasiun/token')).token, true)
        muatHp()
      }, 'Stasiun cetak aktif di perangkat ini'),
  })
}

function matikanHp() {
  hp.simpan(location.origin, '', false)
  muatHp()
}

async function simpan() {
  const { id, nama, ip, port, lebarMm } = form.value
  const body = { nama: nama.trim(), ip: ip.trim(), port, lebarMm }
  if (await run(() => (id ? put(`/printer/${id}`, body) : post('/printer', body)), 'Printer disimpan')) {
    form.value = null
    await run(muat)
  }
}

function hapus(p) {
  konfirmasi(confirm, {
    header: 'Hapus printer?',
    message: `"${p.nama}" dihapus dan tenant yang memakainya kembali dicetak di kasir.`,
    accept: async () => (await run(() => del(`/printer/${p.id}`), 'Printer dihapus')) && run(muat),
  })
}

const tes = (p) =>
  run(async () => {
    await post(`/printer/${p.id}/tes`)
    await muat()
  }, 'Tiket percobaan dikirim ke antrean')

// cetak dari HP ini langsung ke printer, tanpa server: jalur yang dipakai kasir saat offline
const langsung = bisaCetakLangsung()
const tesLangsung = (p) =>
  run(async () => {
    const tiket = { judul: 'TES LANGSUNG', mejaNama: '-', tenant: p.nama, waktu: new Date(), items: [{ qty: 1, nama: 'Dicetak langsung dari HP' }] }
    cetakLangsung(p, escposTiket(tiket, p.lebarMm))
  }, 'Terkirim langsung ke printer')

const ulang = (j) =>
  run(async () => {
    await post(`/cetak/${j.id}/ulang`)
    await muat()
  }, 'Dikirim ulang ke antrean')

async function buatToken() {
  await run(async () => (token.value = (await post('/stasiun/token')).token))
}

async function salinToken() {
  try {
    await navigator.clipboard.writeText(token.value)
    toast.add({ severity: 'success', summary: 'Token disalin', life: 2000 })
  } catch {
    toast.add({ severity: 'warn', summary: 'Salin manual dari kotak token', life: 3000 })
  }
}

const offs = []
onMounted(() => {
  run(muat)
  offs.push(onEvent('cetak', () => muat().catch(() => {})))
})
onBeforeUnmount(() => offs.forEach((off) => off()))
const { cari: cariPrinter, hasil: printerTampil } = useCari(printer, 'nama', 'ip')
</script>

<template>
  <div class="stack gap">
    <PageHeader icon="pi pi-print" title="Printer" subtitle="Printer tiket dapur untuk tiap tenant">
      <button class="pill" @click="form = { nama: '', ip: '', port: 9100, lebarMm: 58 }"><i class="pi pi-plus" /> Tambah printer</button>
    </PageHeader>

    <section class="panel box">
      <div class="head">
        <h3>Stasiun cetak</h3>
        <Tag :value="status.stasiunAktif ? 'Terhubung' : 'Tidak terhubung'" :severity="status.stasiunAktif ? 'success' : 'danger'" />
        <Button v-if="auth.isOwner" label="Buat token stasiun" icon="pi pi-key" size="small" severity="secondary" outlined class="kanan" @click="buatToken" />
      </div>
      <small class="redup">
        Stasiun cetak adalah aplikasi desktop PSD POS di PC kasir. Ia mengambil tiket dari server lalu mencetaknya ke printer di jaringan.
        Stasiun menyala sendiri bersama aplikasinya. Untuk usaha mode online, klik kanan ikon PSD POS di system tray Windows, pilih
        <strong>Server dan stasiun cetak…</strong>, tekan <strong>Pindah ke mode online…</strong>, lalu masuk dengan akun owner atau kasir.
        Tanpa PC, buka halaman ini di aplikasi Android pada HP/tablet kasir lalu tekan <strong>Jadikan perangkat ini stasiun</strong>.
      </small>
      <div v-if="hp" class="head">
        <span>Perangkat ini: <strong>{{ hpStatus?.aktif ? hpStatus.pesan : 'bukan stasiun' }}</strong></span>
        <Button v-if="hpStatus?.aktif" label="Matikan" size="small" severity="danger" outlined class="kanan" @click="matikanHp" />
        <Button v-else label="Jadikan perangkat ini stasiun" icon="pi pi-mobile" size="small" class="kanan" @click="jadikanStasiun" />
      </div>
      <small v-if="hp" class="redup">HP/tablet harus tetap menyala dan tersambung ke WiFi yang sama dengan printer. Boleh logout, stasiun tetap jalan.</small>
      <div v-if="token" class="token">
        <code>{{ token }}</code>
        <Button icon="pi pi-copy" text aria-label="Salin token" @click="salinToken" />
        <small>Token hanya ditampilkan sekali. Membuat token baru membuat token lama tidak berlaku.</small>
      </div>
    </section>

    <section class="panel box">
      <h3>Printer kasir perangkat ini</h3>
      <Select v-model="printerLokal" :options="printer" option-label="nama" option-value="id" placeholder="Ikut printer kasir umum" show-clear fluid />
      <small class="redup">Struk, bill, dan closing dari perangkat ini dicetak ke printer yang dipilih. Untuk dua kasir, tiap perangkat memilih printernya sendiri. Langsung berlaku.</small>
    </section>

    <section class="panel box">
      <h3>Daftar printer</h3>
      <CariInput v-model="cariPrinter" placeholder="Cari printer…" />
      <DataTable paginator :rows="10" :rows-per-page-options="[10, 25, 50]" :always-show-paginator="false" :value="printerTampil" size="small" empty-message="Belum ada printer">
        <Column field="nama" header="Nama" />
        <Column header="Alamat"><template #body="{ data }">{{ data.ip }}:{{ data.port }}</template></Column>
        <Column header="Kertas"><template #body="{ data }">{{ data.lebarMm }} mm</template></Column>
        <Column header="Antrean">
          <template #body="{ data }">
            <Tag v-if="data.antri" :value="`${data.antri} menunggu`" severity="warn" />
            <span v-else class="redup">—</span>
          </template>
        </Column>
        <Column>
          <template #body="{ data }">
            <Button label="Tes cetak" size="small" outlined severity="secondary" @click="tes(data)" />
            <Button v-if="langsung" label="Tes langsung" size="small" text severity="secondary" title="Cetak dari HP ini tanpa server, jalur yang dipakai saat offline" @click="tesLangsung(data)" />
            <Button icon="pi pi-pencil" text severity="secondary" aria-label="Ubah" @click="form = { ...data }" />
            <Button v-if="auth.isOwner" icon="pi pi-trash" text severity="danger" aria-label="Hapus" @click="hapus(data)" />
          </template>
        </Column>
      </DataTable>
      <small class="redup">Hubungkan tiap tenant ke printernya di Master Data › Tenant. Dua tenant boleh memakai satu printer.</small>
    </section>

    <section class="panel box">
      <h3>Riwayat cetak</h3>
      <div class="filter">
        <button class="pill" @click="filter.rentang = [hari(), hari()]">Hari ini</button>
        <button class="pill" @click="filter.rentang = [hari(-1), hari(-1)]">Kemarin</button>
        <DatePicker v-model="filter.rentang" selection-mode="range" date-format="dd/mm/yy" :manual-input="false" show-icon />
        <Select v-model="filter.jenis" :options="JENIS" option-label="label" option-value="value" placeholder="Semua jenis" />
        <Select v-model="filter.printer" :options="[{ id: null, nama: 'Semua printer' }, ...printer]" option-label="nama" option-value="id" placeholder="Semua printer" />
        <Select v-model="filter.status" :options="STATUS_FILTER" option-label="label" option-value="value" placeholder="Semua status" />
        <InputText v-model="filter.q" placeholder="Cari meja / atas nama / no. bill…" maxlength="100" />
      </div>
      <small class="redup">
        {{ riwayat.length }} tiket{{ riwayat.length >= MAKS_RIWAYAT ? ` (dibatasi ${MAKS_RIWAYAT} terbaru, persempit filternya)` : '' }}
      </small>
      <DataTable :value="riwayat" size="small" paginator :rows="20" :rows-per-page-options="[20, 50, 100]" empty-message="Tidak ada tiket yang cocok">
        <Column header="Waktu"><template #body="{ data }">{{ tgl(data.dibuatAt) }}</template></Column>
        <Column header="Tiket">
          <template #body="{ data }">{{ data.judul }}<small v-if="data.bill" class="redup"> #{{ data.bill }}</small></template>
        </Column>
        <Column field="tenant" header="Tenant" />
        <Column header="Meja">
          <template #body="{ data }">{{ data.mejaNama }}<small v-if="data.atasNama" class="redup"><br />{{ data.atasNama }}</small></template>
        </Column>
        <Column field="printer" header="Printer" />
        <Column header="Status">
          <template #body="{ data }">
            <Tag :value="STATUS[data.status].label" :severity="STATUS[data.status].severity" />
            <small v-if="data.status === 'antri' && data.percobaan" class="redup"><br />coba {{ data.percobaan }}× · {{ data.galat }}</small>
            <small v-else-if="data.galat" class="redup"><br />{{ data.galat }}</small>
          </template>
        </Column>
        <Column>
          <template #body="{ data }">
            <Button label="Cetak ulang" size="small" text @click="ulang(data)" />
          </template>
        </Column>
      </DataTable>
    </section>

    <Dialog :visible="!!form" modal :header="form?.id ? 'Ubah printer' : 'Tambah printer'" :style="{ width: '26rem' }" @update:visible="form = null">
      <div v-if="form" class="stack">
        <label for="nama">Nama (mis. Printer Tenant A dan B)</label>
        <InputText id="nama" v-model="form.nama" maxlength="100" autofocus fluid />
        <label for="ip">Alamat IP printer</label>
        <InputText id="ip" v-model="form.ip" maxlength="100" placeholder="192.168.1.50" fluid />
        <label for="port">Port</label>
        <InputNumber id="port" v-model="form.port" :min="1" :max="65535" :use-grouping="false" fluid />
        <label>Lebar kertas</label>
        <SelectButton v-model="form.lebarMm" :options="LEBAR" option-label="label" option-value="value" :allow-empty="false" />
      </div>
      <template #footer>
        <Button label="Simpan" icon="pi pi-check" :disabled="!form?.nama.trim() || !form?.ip.trim() || !form?.port" @click="simpan" />
      </template>
    </Dialog>
  </div>
</template>

<style scoped>
.filter {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin: 8px 0;
}
.gap {
  gap: 14px;
}
.box {
  padding: 14px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.head {
  display: flex;
  align-items: center;
  gap: 10px;
}
.head h3 {
  margin: 0;
}
.kanan {
  margin-left: auto;
}
h3 {
  margin: 0;
}
.redup {
  color: var(--p-text-muted-color);
}
.token {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  padding: 10px 12px;
  border: 1px dashed var(--p-primary-color);
  border-radius: 10px;
}
.token code {
  font-size: 0.95rem;
  word-break: break-all;
}
</style>
