<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { get, post } from '@/api/http'
import { onEvent } from '@/composables/useEvents'
import { useRun } from '@/composables/useRun'

const BATAS = 10 // menit; merah bila lebih lama
const run = useRun()
const items = ref([])
const filterTenant = ref(null)
const kini = ref(Date.now())

const muat = async () => (items.value = await get('/monitor/pesanan'))
const menit = (i) => Math.max(0, Math.floor((kini.value - Date.parse(i.dikirimAt)) / 60000))
const lama = (n) => (n < 60 ? `${n}m` : `${Math.floor(n / 60)}j ${n % 60}m`)

const tenant = computed(() => [...new Map(items.value.map((i) => [i.tenantId, { id: i.tenantId, nama: i.tenant }])).values()])
const tampil = computed(() => items.value.filter((i) => !filterTenant.value || i.tenantId === filterTenant.value))
const telat = computed(() => tampil.value.filter((i) => menit(i) >= BATAS).length)
const tempat = (i) => i.mejaNama || i.atasNama || `Bill #${i.pesananId}`

// satu kartu per bill (meja); item diurutkan tertua dulu, kartu diurutkan dari yang paling lama menunggu (items sudah terurut dari server)
const kartu = computed(() => {
  const m = new Map()
  for (const i of tampil.value) {
    if (!m.has(i.pesananId)) m.set(i.pesananId, { id: i.pesananId, tempat: tempat(i), items: [] })
    m.get(i.pesananId).items.push(i)
  }
  return [...m.values()].map((k) => ({ ...k, umur: menit(k.items[0]) }))
})
const warna = (n) => (n >= BATAS ? 'merah' : n >= BATAS / 2 ? 'kuning' : '')

const sampai = (pesananId, itemIds) =>
  run(async () => {
    await post(`/pesanan/${pesananId}/sampai`, { sampai: true, itemIds })
    await muat()
  }, 'Ditandai sampai')

const offs = []
onMounted(() => {
  run(muat)
  const t = setInterval(() => (kini.value = Date.now()), 30000)
  const diam = () => muat().catch(() => {})
  offs.push(() => clearInterval(t), onEvent('pesanan', diam), onEvent('dapur', diam))
})
onBeforeUnmount(() => offs.forEach((off) => off()))
</script>

<template>
  <div class="stack gap">
    <PageHeader icon="pi pi-hourglass" title="Monitor Pesanan" subtitle="Item yang sudah dikirim ke tenant dan belum sampai di meja">
      <Select v-model="filterTenant" :options="tenant" option-label="nama" option-value="id" placeholder="Semua tenant" show-clear class="pilih" />
    </PageHeader>

    <div class="ringkas">
      <Tag :value="`${tampil.length} item di ${kartu.length} meja`" severity="secondary" />
      <Tag v-if="telat" :value="`${telat} lewat ${BATAS} menit`" severity="danger" />
    </div>

    <section v-if="!kartu.length" class="panel kosong"><i class="pi pi-check-circle" /> Tidak ada pesanan yang menunggu.</section>
    <div v-else class="grid">
      <article v-for="k in kartu" :key="k.id" class="kartu" :class="warna(k.umur)">
        <header>
          <strong>{{ k.tempat }}</strong>
          <span class="umur"><i class="pi pi-hourglass" /> {{ lama(k.umur) }}</span>
        </header>
        <ul>
          <li v-for="i in k.items" :key="i.id">
            <span class="isi">
              <span>{{ i.qty }}× {{ i.nama }}<small v-if="i.opsi" class="redup"> · {{ i.opsi }}</small></span>
              <small v-if="i.catatan" class="redup">“{{ i.catatan }}”</small>
              <small class="redup">{{ i.tenant }} · {{ i.diprosesAt ? 'sedang dibuat' : 'antre' }} · {{ lama(menit(i)) }}</small>
            </span>
            <button class="cek" :title="`${i.nama} sudah sampai`" aria-label="Sudah sampai" @click="sampai(k.id, [i.id])"><i class="pi pi-check" /></button>
          </li>
        </ul>
        <Button
          v-if="k.items.length > 1"
          label="Semua sudah sampai"
          icon="pi pi-check-circle"
          size="small"
          severity="success"
          outlined
          @click="sampai(k.id, k.items.map((i) => i.id))"
        />
      </article>
    </div>
  </div>
</template>

<style scoped>
.gap {
  gap: 14px;
}
.ringkas {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}
.kosong {
  padding: 20px;
  color: var(--p-text-muted-color);
}
.grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 20rem), 1fr));
  gap: 12px;
  align-items: start;
}
.kartu {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px 14px;
  border: 1px solid var(--p-content-border-color);
  border-top: 5px solid #94a3b8;
  border-radius: 12px;
  background: var(--p-content-background);
}
.kartu.kuning {
  border-top-color: #f59e0b;
}
.kartu.merah {
  border-top-color: #dc2626;
  background: color-mix(in srgb, #dc2626 7%, var(--p-content-background));
}
header {
  display: flex;
  justify-content: space-between;
  align-items: baseline;
  gap: 8px;
}
header strong {
  font-size: 1.1rem;
}
.umur {
  font-weight: 800;
  white-space: nowrap;
}
.kuning .umur {
  color: #b45309;
}
.merah .umur {
  color: #dc2626;
}
ul {
  display: flex;
  flex-direction: column;
  margin: 0;
  padding: 0;
  list-style: none;
}
li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 7px 0;
  border-top: 1px solid var(--p-content-border-color);
}
li:first-child {
  border-top: 0;
}
.isi {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
}
.cek {
  flex: none;
  width: 2.25rem;
  height: 2.25rem;
  border: 1px solid var(--p-green-500);
  border-radius: 50%;
  background: transparent;
  color: var(--p-green-600);
  cursor: pointer;
}
.cek:hover {
  background: color-mix(in srgb, var(--p-green-500) 15%, transparent);
}
</style>
