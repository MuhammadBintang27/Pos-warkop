<script setup>
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { get, put } from '@/api/http'
import { onEvent } from '@/composables/useEvents'
import { SEMUA, useArea } from '@/composables/useArea'
import { cocokNama } from '@/composables/useCari'
import { useRun } from '@/composables/useRun'
import { useAuthStore } from '@/stores/auth'
import { useKasirStore } from '@/stores/kasir'
import { rp } from '@/utils/format'

// Posisi dalam satuan 1% lebar kanvas, sehingga denah ikut membesar/mengecil seperti gambar.
const W = 9
const H = 7
const KOLOM = 9
const MAX_Y = 400

const router = useRouter()
const auth = useAuthStore()
const kasir = useKasirStore()
const run = useRun()

const denah = ref({ area: [], meja: [], takeaway: [], takeawayGantung: [] })
// mode Gantung: denah yang sama, tapi yang tampil terisi adalah meja asal bill gantung (mejanya sendiri sudah bebas)
const MODE = [{ id: 'aktif', nama: 'Aktif' }, { id: 'gantung', nama: 'Gantung' }]
const mode = ref('aktif')
const modeGantung = computed(() => mode.value === 'gantung')
const bills = (m) => (modeGantung.value ? (m.gantung ?? []) : m.pesanan)
const jumlahGantung = computed(
  () => denah.value.meja.reduce((n, m) => n + (m.gantung?.length ?? 0), 0) + (denah.value.takeawayGantung?.length ?? 0),
)
const pilihan = ref(null) // meja dengan beberapa bill gantung: pilih yang dibuka
// tiap area punya denah sendiri: hanya meja area yang dipilih yang tampil dan diatur
const { tabs, aktif, pilih, cocok } = useArea(denah, { kunci: 'denah.area' })
const meja = computed(() => denah.value.meja.filter(cocok))
// tab "Bawa pulang" di samping tab area; tanpa area tetap ada tab "Meja" supaya bisa kembali
const BAWA = 'bawa'
const bawa = ref(false)
const tabTampil = computed(() => [...(tabs.value.length ? tabs.value : [{ id: SEMUA, nama: 'Meja' }]), { id: BAWA, nama: 'Bawa pulang' }])
function pilihTab(id) {
  bawa.value = id === BAWA
  if (!bawa.value) pilih.value = id
}
const cari = ref('')
// di kanvas meja yang tidak cocok hanya diredupkan, supaya letak denah tidak berantakan
const redup = (m) => !cocokNama(cari.value, m.nama, ...bills(m).map((p) => p.atasNama))
const takeSemua = computed(() => (modeGantung.value ? (denah.value.takeawayGantung ?? []) : denah.value.takeaway))
const takeTampil = computed(() => takeSemua.value.filter((p) => cocokNama(cari.value, p.atasNama, `#${p.id}`)))
const posisi = reactive({})
const edit = ref(false)
const kanvas = ref()
let seret = null

const clamp = (v, min, max) => Math.min(max, Math.max(min, v))
const snap = (v) => Math.round(v * 2) / 2
const auto = (i) => ({ x: 1 + (i % KOLOM) * (W + 1.8), y: 1 + Math.floor(i / KOLOM) * (H + 1.5) })
const total = (m) => bills(m).reduce((s, p) => s + p.total, 0)
const tamu = (m) => bills(m).reduce((s, p) => s + (p.jumlahOrang ?? 0), 0)
// lama duduk dihitung dari bill tertua di meja; diperbarui tiap 30 detik
const kini = ref(Date.now())
const menit = (m) => (bills(m).length ? Math.floor((kini.value - Math.min(...bills(m).map((p) => Date.parse(p.dibuatAt) || kini.value))) / 60000) : 0)
// menunggu = menit sejak item tertua yang belum ditandai sampai (null bila semua sudah sampai)
const menungguMenit = (list) => {
  const t = list.map((p) => Date.parse(p.tungguSejak)).filter((x) => x)
  return t.length ? Math.floor((kini.value - Math.min(...t)) / 60000) : null
}
const tunggu = (m) => (modeGantung.value ? null : menungguMenit(m.pesanan))
const TUNGGU_MERAH = 10
const lama = (n) => (n < 60 ? `${Math.max(n, 0)}m` : `${Math.floor(n / 60)}j ${n % 60}m`)
const tinggi = computed(() => Math.max(52, ...meja.value.map((m) => (posisi[m.id]?.y ?? 0) + H + 2)))

function sinkron() {
  meja.value.forEach((m, i) => {
    if (edit.value && posisi[m.id]) return
    posisi[m.id] = { x: m.posX ?? auto(i).x, y: m.posY ?? auto(i).y }
  })
}

async function muat() {
  denah.value = await get('/meja')
  sinkron()
}

function buka(m) {
  if (edit.value) return
  if (modeGantung.value) {
    const g = m.gantung ?? []
    if (g.length === 1) bukaBill(g[0].id)
    else if (g.length) pilihan.value = m
    return
  }
  run(async () => {
    await kasir.bukaMeja(m)
    router.push('/')
  })
}

function bukaBill(id) {
  run(async () => {
    await kasir.bukaPesanan(id)
    router.push('/')
  })
}

function mulaiSeret(e, m) {
  if (!edit.value) return
  const r = kanvas.value.getBoundingClientRect()
  const p = posisi[m.id]
  seret = {
    id: m.id,
    r,
    dx: e.clientX - (r.left + (p.x / 100) * r.width),
    dy: e.clientY - (r.top + (p.y / 100) * r.width),
  }
  e.currentTarget.setPointerCapture(e.pointerId)
}

function geser(e) {
  if (!seret) return
  const { r, dx, dy, id } = seret
  posisi[id] = {
    x: snap(clamp(((e.clientX - dx - r.left) / r.width) * 100, 0, 100 - W)),
    y: snap(clamp(((e.clientY - dy - r.top) / r.width) * 100, 0, MAX_Y - H)),
  }
}

const selesaiSeret = () => (seret = null)
const susun = () => meja.value.forEach((m, i) => (posisi[m.id] = auto(i)))

async function simpan() {
  const body = { meja: meja.value.map((m) => ({ id: m.id, posX: posisi[m.id].x, posY: posisi[m.id].y })) }
  if (await run(() => put('/meja/posisi', body), 'Denah disimpan')) {
    edit.value = false
    await run(muat)
  }
}

function batalEdit() {
  edit.value = false
  run(muat)
}

watch(aktif, sinkron)

const offs = []
onMounted(() => {
  run(muat)
  const t = setInterval(() => (kini.value = Date.now()), 30000)
  offs.push(() => clearInterval(t))
  const diam = () => muat().catch(() => {})
  offs.push(onEvent('meja', diam), onEvent('pesanan', diam))
})
onBeforeUnmount(() => offs.forEach((off) => off()))
</script>

<template>
  <div class="stack gap">
    <PageHeader
      icon="pi pi-map"
      title="Denah Meja"
      :subtitle="edit ? 'Seret meja untuk mengatur letaknya' : 'Ketuk meja untuk mulai memesan'"
    >
      <template v-if="auth.isKasir && !bawa && !modeGantung">
        <button v-if="!edit" class="pill" @click="edit = true"><i class="pi pi-pencil" /> Atur denah</button>
        <template v-else>
          <button class="pill" @click="susun"><i class="pi pi-th-large" /> Susun otomatis</button>
          <button class="pill" @click="batalEdit">Batal</button>
          <button class="pill" @click="simpan"><i class="pi pi-check" /> Simpan</button>
        </template>
      </template>
    </PageHeader>

    <SelectButton
      v-model="mode"
      :options="MODE"
      option-label="nama"
      option-value="id"
      :allow-empty="false"
      :disabled="edit"
      class="area"
    >
      <template #option="{ option }">
        {{ option.nama }}<Badge v-if="option.id === 'gantung' && jumlahGantung" :value="jumlahGantung" severity="warn" class="nbadge" />
      </template>
    </SelectButton>

    <SelectButton
      :model-value="bawa ? BAWA : aktif"
      :options="tabTampil"
      option-label="nama"
      option-value="id"
      :allow-empty="false"
      :disabled="edit"
      class="area"
      @update:model-value="pilihTab"
    />

    <CariInput v-if="!edit" v-model="cari" class="cari" placeholder="Cari meja / atas nama…" />

    <section v-if="bawa" class="panel">
      <div v-if="takeTampil.length" class="take">
        <button v-for="p in takeTampil" :key="p.id" @click="bukaBill(p.id)">
          #{{ p.id }} {{ p.atasNama }} · {{ rp(p.total) }}
          <span v-if="!modeGantung && menungguMenit([p]) !== null" class="tunggu-teks" :class="{ merah: menungguMenit([p]) >= TUNGGU_MERAH }">
            · <i class="pi pi-hourglass" /> {{ lama(menungguMenit([p])) }}
          </span>
        </button>
      </div>
      <p v-else class="none">
        {{ cari.trim() && takeSemua.length ? 'Tidak ada yang cocok.' : modeGantung ? 'Tidak ada bill gantung tanpa meja.' : 'Tidak ada pesanan bawa pulang yang terbuka.' }}
      </p>
    </section>

    <template v-else>
    <div class="legend">
      <span><i class="sw" /> Kosong</span>
      <span><i class="sw terisi" /> {{ modeGantung ? 'Ada bill gantung' : 'Terisi' }}</span>
      <span><i class="sw kuning" /> Duduk &gt; 1 jam</span>
      <span><i class="sw merah" /> Duduk &gt; 2 jam</span>
      <span><i class="pi pi-hourglass" /> Pesanan belum sampai (merah &gt; {{ TUNGGU_MERAH }} menit)</span>
    </div>

    <section class="panel scroll">
      <div class="wrap">
        <div ref="kanvas" class="kanvas" :class="{ edit }" :style="{ '--h': tinggi }">
          <button
            v-for="m in meja"
            :key="m.id"
            class="meja"
            :class="{ terisi: bills(m).length, redup: !edit && redup(m) }"
            :style="{ '--x': posisi[m.id]?.x, '--y': posisi[m.id]?.y }"
            @click="buka(m)"
            @pointerdown="mulaiSeret($event, m)"
            @pointermove="geser"
            @pointerup="selesaiSeret"
            @pointercancel="selesaiSeret"
          >
            <i v-for="k in 4" :key="k" class="kursi" :class="`k${k}`" aria-hidden="true" />
            <span class="papan">
              <strong>{{ m.nama }}</strong>
              <small>
                {{ bills(m).length ? rp(total(m)) : modeGantung ? '-' : 'Kosong' }}
                <span v-if="tamu(m)" class="tamu" :aria-label="`${tamu(m)} tamu`"><i class="pi pi-users" />{{ tamu(m) }}</span>
              </small>
            </span>
            <span v-if="tunggu(m) !== null" class="tunggu" :class="{ merah: tunggu(m) >= TUNGGU_MERAH }" title="Ada pesanan yang belum ditandai sampai">
              <i class="pi pi-hourglass" /> {{ lama(tunggu(m)) }}
            </span>
            <span v-if="bills(m).length > 1" class="bill">{{ bills(m).length }} bill</span>
            <span v-if="bills(m).length" class="lama" :class="{ kuning: menit(m) >= 60, merah: menit(m) >= 120 }">
              <i class="pi pi-clock" /> {{ lama(menit(m)) }}
            </span>
          </button>
        </div>
      </div>
      <p v-if="modeGantung && meja.length && !meja.some((m) => m.gantung?.length)" class="none">Tidak ada bill gantung{{ tabs.length ? ' di area ini' : '' }}.</p>
      <p v-if="!meja.length" class="none">Belum ada meja{{ tabs.length ? ' di area ini' : '' }}. Tambahkan di Master Data › Meja.</p>
    </section>
    </template>

    <Dialog :visible="!!pilihan" modal :header="`Bill gantung ${pilihan?.nama ?? ''}`" :style="{ width: '24rem' }" @update:visible="pilihan = null">
      <div v-if="pilihan" class="take">
        <button v-for="p in pilihan.gantung" :key="p.id" @click="bukaBill(p.id)">
          #{{ p.id }} {{ p.atasNama }} · {{ rp(p.total) }}
        </button>
      </div>
    </Dialog>
  </div>
</template>

<style scoped>
.take {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.take button {
  padding: 10px 12px;
  border: 1px solid var(--p-primary-color);
  border-radius: 8px;
  background: color-mix(in srgb, var(--p-primary-color) 12%, var(--p-content-background));
  color: var(--accent-text);
  font: inherit;
  font-weight: 600;
  cursor: pointer;
}
.gap {
  gap: 14px;
}
.nbadge {
  margin-left: 6px;
}
.area {
  align-self: flex-start;
  flex-wrap: wrap;
}
.legend {
  display: flex;
  gap: 16px;
  color: var(--p-text-muted-color);
}
.legend span {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}
.sw {
  width: 16px;
  height: 16px;
  border-radius: 5px;
  border: 1.5px solid var(--p-content-border-color);
  background: var(--p-content-background);
}
.sw {
  border: 0;
  background: #cbd5e1;
}
.sw.terisi {
  background: var(--p-primary-500);
}
.sw.kuning {
  background: #f59e0b;
}
.sw.merah {
  background: #dc2626;
}
.lama {
  position: absolute;
  bottom: -8px;
  left: 50%;
  transform: translateX(-50%);
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 1px 6px;
  border-radius: 999px;
  font-size: 0.68rem;
  font-weight: 700;
  white-space: nowrap;
  background: #475569;
  color: #fff;
}
.tamu {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  margin-left: 4px;
  font-weight: 700;
  color: var(--accent-text);
}
.tamu .pi {
  font-size: 0.7rem;
}
.tunggu {
  position: absolute;
  top: -8px;
  left: -6px;
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 1px 6px;
  border-radius: 999px;
  font-size: 0.68rem;
  font-weight: 700;
  background: #f59e0b;
  color: #1f1300;
}
.tunggu.merah {
  background: #dc2626;
  color: #fff;
}
.tunggu-teks {
  color: #b45309;
}
.tunggu-teks.merah {
  color: #dc2626;
}
.lama .pi {
  font-size: 0.6rem;
}
.lama.kuning {
  background: #f59e0b;
  color: #1f1300;
}
.lama.merah {
  background: #dc2626;
  color: #fff;
}
.scroll {
  padding: 12px;
  overflow-x: auto;
}
.wrap {
  container-type: inline-size;
  min-width: 860px;
}
.kanvas {
  position: relative;
  height: calc(var(--h) * 1cqw);
  border-radius: 12px;
  /* lantai lebih gelap dari alas meja supaya meja menonjol (ikut mode gelap karena dicampur dari warna teks) */
  background: color-mix(in srgb, var(--p-text-color) 9%, var(--p-content-background));
}
.kanvas.edit {
  background-image: radial-gradient(circle, var(--p-content-border-color) 1px, transparent 1px);
  background-size: 2cqw 2cqw;
}
.meja {
  position: absolute;
  left: calc(var(--x) * 1cqw);
  top: calc(var(--y) * 1cqw);
  width: 9cqw;
  height: 7cqw;
  padding: 0;
  /* alas berbingkai: batas jelas meja + kursinya milik siapa */
  border: 1px solid var(--p-content-border-color);
  border-radius: 1cqw;
  background: var(--p-content-background);
  box-shadow: 0 2px 6px rgb(0 0 0 / 0.12);
  font: inherit;
  cursor: pointer;
  --dudukan: radial-gradient(circle at 40% 35%, #f1f5f9, #cbd5e1 75%);
  --sandaran: linear-gradient(#94a3b8, #64748b);
}
.meja.terisi {
  border-color: var(--p-primary-color);
  background: color-mix(in srgb, var(--p-primary-color) 14%, var(--p-content-background));
  --dudukan: radial-gradient(circle at 40% 35%, var(--p-primary-200), var(--p-primary-500) 70%);
  --sandaran: linear-gradient(var(--p-primary-700), var(--p-primary-900));
}
/* kursi tampak atas: sandaran di sisi luar, dudukan menghadap meja */
.kursi {
  position: absolute;
  width: 20%;
  height: 17%;
  filter: drop-shadow(0 1px 1.5px rgb(60 40 20 / 0.3));
}
.kursi::before,
.kursi::after {
  content: '';
  position: absolute;
}
.kursi::before {
  inset: 0 0 auto;
  height: 30%;
  border-radius: 6px 6px 2px 2px;
  background: var(--sandaran);
}
.kursi::after {
  inset: 38% 8% 0;
  border-radius: 25%;
  background: var(--dudukan);
}
.k1,
.k2 {
  top: 5%;
}
.k3,
.k4 {
  bottom: 5%;
  transform: rotate(180deg);
}
.k1,
.k3 {
  left: 26%;
}
.k2,
.k4 {
  left: 54%;
}
/* papan meja bermotif kayu */
.papan {
  position: absolute;
  inset: 23% 7%;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 2px;
  /* meja kosong kayu pucat, supaya hanya meja terisi yang berwarna kuat */
  border: 1px solid #c9b79c;
  border-radius: 0.9cqw;
  background: repeating-linear-gradient(90deg, rgb(90 55 20 / 0.05) 0 2px, transparent 2px 11px),
    linear-gradient(160deg, #f1e9dd, #dfd2bf);
  box-shadow: inset 0 1px 0 rgb(255 255 255 / 0.5), inset 0 -3px 0 rgb(90 55 20 / 0.18), 0 4px 10px rgb(60 40 20 / 0.25);
  white-space: nowrap;
}
.meja.terisi .papan {
  background: repeating-linear-gradient(90deg, rgb(90 55 20 / 0.07) 0 2px, transparent 2px 11px),
    linear-gradient(160deg, #e6b878, #c98f4a);
  border-color: #b98a52;
  outline: 3px solid color-mix(in srgb, var(--p-primary-color) 60%, transparent);
  outline-offset: 2px;
}
.meja strong {
  font-size: max(12px, 1.4cqw);
  font-weight: 800;
  color: #3f2a14;
}
.meja small {
  font-size: max(10px, 1.1cqw);
  font-weight: 600;
  color: #6b4f2c;
}
.meja.terisi small {
  padding: 0 0.5cqw;
  border-radius: 999px;
  background: #fff;
  color: #92400e;
  font-weight: 800;
}
.bill {
  position: absolute;
  top: -8px;
  right: -6px;
  padding: 1px 7px;
  border-radius: 999px;
  font-size: 0.7rem;
  font-weight: 700;
  background: var(--p-primary-color);
  color: var(--p-primary-contrast-color);
}
.meja.redup {
  opacity: 0.25;
}
/* jarak antar elemen sudah diatur .gap, margin bawaan CariInput tidak perlu */
.gap > .cari {
  margin-bottom: 0;
}
.kanvas.edit .meja {
  cursor: grab;
  border-style: dashed;
  touch-action: none;
  user-select: none;
}
.none {
  margin: 8px;
  color: var(--p-text-muted-color);
}
</style>
