<script setup>
import { computed, onMounted, ref } from 'vue'
import { useCari } from '@/composables/useCari'
import { useConfirm } from 'primevue/useconfirm'
import { del, get, post, put } from '@/api/http'
import { useRun } from '@/composables/useRun'
import { useAuthStore } from '@/stores/auth'
import { konfirmasi } from '@/utils/confirm'
import { rp } from '@/utils/format'

const confirm = useConfirm()
const run = useRun()
const auth = useAuthStore()

const tenant = ref([])
const form = ref(null)

const printer = ref([])
const menu = ref([])
const isiSemua = ref(null)
// warna penanda kartu tenant di modal kasir; tingkat 500-600 supaya garisnya jelas di mode terang maupun gelap
const WARNA = [
  '#ef4444', '#f97316', '#d97706', '#65a30d', '#16a34a', '#0d9488', '#0891b2', '#2563eb', '#4f46e5', '#9333ea', '#db2777', '#78716c',
  '#b91c1c', '#c2410c', '#ca8a04', '#4d7c0f', '#059669', '#0f766e', '#0284c7', '#1d4ed8', '#7c3aed', '#c026d3', '#e11d48', '#475569',
]

async function muat() {
  ;[tenant.value, printer.value, menu.value] = await Promise.all([
    get('/tenant'),
    get('/printer'),
    get('/menu').then((r) => r.kategori.flatMap((k) => k.menu)),
  ])
}

// salinan tarif per menu tenant ini; baru dikirim saat Simpan
function ubah(t) {
  isiSemua.value = null
  form.value = { ...t, menu: menu.value.filter((m) => m.tenantId === t.id).map((m) => ({ id: m.id, nama: m.nama, harga: m.harga, komisi: m.komisi })) }
}

const namaPrinter = (id) => printer.value.find((p) => p.id === id)?.nama

const isiTenant = ({ nama, komisiPersen, komisiPerMenu, milikSendiri, printerId, tanpaTiket, warna }) => ({
  nama: nama.trim(),
  komisiPersen: komisiPersen || 0,
  komisiPerMenu,
  milikSendiri,
  printerId: printerId ?? null,
  tanpaTiket,
  warna: warna || '',
})

// saklar tiket dapur di tabel: satu tenant, atau semua sekaligus (id kosong)
const mengubahTiket = ref(false)
const adaNyala = computed(() => tenant.value.some((t) => !t.tanpaTiket))
const adaMati = computed(() => tenant.value.some((t) => t.tanpaTiket))
async function setTiket(cetak, id) {
  mengubahTiket.value = true
  for (const t of tenant.value) if (!id || t.id === id) t.tanpaTiket = !cetak
  await run(async () => {
    // data terbaru dulu, supaya komisi atau printer yang baru diubah perangkat lain tidak tertimpa
    const ubah = (await get('/tenant')).filter((t) => (!id || t.id === id) && t.tanpaTiket === cetak)
    for (const t of ubah) await put(`/tenant/${t.id}`, isiTenant({ ...t, tanpaTiket: !cetak }))
  }, `Tiket dapur ${id ? '' : 'semua tenant '}${cetak ? 'dicetak' : 'tidak dicetak'}`)
  await run(muat) // gagal di tengah: saklar kembali ke keadaan sebenarnya di server
  mengubahTiket.value = false
}

async function simpan() {
  const { id } = form.value
  const body = {
    ...isiTenant(form.value),
    komisiMenu: (form.value.menu ?? []).map((m) => ({ menuId: m.id, komisi: m.komisi || 0 })),
  }
  if (await run(() => (id ? put(`/tenant/${id}`, body) : post('/tenant', body)), 'Tenant disimpan')) {
    form.value = null
    await run(muat)
  }
}

function hapus(t) {
  konfirmasi(confirm, {
    header: 'Hapus tenant?',
    message: `"${t.nama}" akan dihapus. Tenant yang masih punya menu aktif tidak bisa dihapus.`,
    accept: async () => (await run(() => del(`/tenant/${t.id}`), 'Tenant dihapus')) && run(muat),
  })
}

onMounted(() => run(muat))
const { cari: cariTenant, hasil: tenantTampil } = useCari(tenant, 'nama')
</script>

<template>
  <div class="stack gap">
    <PageHeader icon="pi pi-shop" title="Tenant" subtitle="Penjual di tempatmu dan bagi hasilnya">
      <button class="pill" @click="form = { nama: '', komisiPersen: 0, komisiPerMenu: false, milikSendiri: false, printerId: null, tanpaTiket: false, warna: '' }"><i class="pi pi-plus" /> Tambah tenant</button>
    </PageHeader>

    <section class="panel box">
      <CariInput v-model="cariTenant" placeholder="Cari tenant…" />
      <div class="sw semua">
        <span>Cetak tiket dapur semua tenant</span>
        <Button label="Nyalakan semua" icon="pi pi-print" size="small" severity="secondary" outlined :disabled="!adaMati || mengubahTiket" @click="setTiket(true)" />
        <Button label="Matikan semua" icon="pi pi-mobile" size="small" severity="secondary" outlined :disabled="!adaNyala || mengubahTiket" @click="setTiket(false)" />
      </div>
      <DataTable paginator :rows="10" :rows-per-page-options="[10, 25, 50]" :always-show-paginator="false" :value="tenantTampil" size="small" empty-message="Belum ada tenant">
        <Column field="nama" header="Nama" />
        <Column header="Tiket dapur">
          <template #body="{ data }">
            <div class="sw">
              <ToggleSwitch
                :model-value="!data.tanpaTiket"
                :disabled="mengubahTiket"
                :aria-label="`Cetak tiket dapur ${data.nama}`"
                @update:model-value="setTiket($event, data.id)"
              />
              <span>{{ data.tanpaTiket ? 'Hanya ke HP' : (namaPrinter(data.printerId) ?? 'Kasir') }}</span>
            </div>
          </template>
        </Column>
        <Column header="Komisi untuk pemilik tempat">
          <template #body="{ data }">
            <Tag v-if="data.milikSendiri" value="Milik sendiri" severity="info" />
            <template v-else-if="data.komisiPerMenu">Per menu</template>
            <template v-else>{{ data.komisiPersen }}%</template>
          </template>
        </Column>
        <Column>
          <template #body="{ data }">
            <Button icon="pi pi-pencil" text severity="secondary" aria-label="Ubah" @click="ubah(data)" />
            <Button v-if="auth.isOwner" icon="pi pi-trash" text severity="danger" aria-label="Hapus" @click="hapus(data)" />
          </template>
        </Column>
      </DataTable>
      <small class="hint">
        Setiap menu dimiliki satu tenant. Tiket dapur dicetak terpisah per tenant, dan laporan menghitung setoran
        tenant setelah dipotong komisi.
      </small>
    </section>

    <Dialog :visible="!!form" modal :header="form?.id ? 'Ubah tenant' : 'Tambah tenant'" :style="{ width: '24rem' }" @update:visible="form = null">
      <div v-if="form" class="stack">
        <label for="nama">Nama tenant</label>
        <InputText id="nama" v-model="form.nama" maxlength="100" autofocus fluid />
        <div class="sw">
          <ToggleSwitch v-model="form.milikSendiri" input-id="sendiri" />
          <label for="sendiri">Milik sendiri (tanpa bagi hasil dan setoran)</label>
        </div>
        <template v-if="!form.milikSendiri">
          <label>Jenis komisi untuk pemilik tempat</label>
          <SelectButton
            v-model="form.komisiPerMenu"
            :options="[{ label: 'Persen', value: false }, { label: 'Rupiah per menu', value: true }]"
            option-label="label"
            option-value="value"
            :allow-empty="false"
          />
        </template>
        <template v-if="form.milikSendiri || !form.komisiPerMenu">
          <label for="komisi">Komisi untuk pemilik tempat (%)</label>
          <InputNumber
            id="komisi"
            :model-value="form.milikSendiri ? 100 : form.komisiPersen"
            :disabled="form.milikSendiri"
            suffix="%"
            :min="0"
            :max="100"
            :max-fraction-digits="2"
            fluid
            @update:model-value="form.komisiPersen = $event"
          />
        </template>
        <template v-else>
          <small v-if="!form.menu?.length" class="hint">
            {{ form.id ? 'Tenant ini belum punya menu.' : 'Simpan tenant dulu, lalu tambahkan menunya.' }} Komisi tiap menu bisa diisi di sini atau di form menu.
          </small>
          <template v-else>
            <small class="hint">Rupiah per porsi terjual untuk pemilik tempat. Diskon bill ditanggung tenant.</small>
            <div class="sw">
              <MoneyInput v-model="isiSemua" placeholder="Isi semua" />
              <Button label="Terapkan" severity="secondary" outlined :disabled="isiSemua == null" @click="form.menu.forEach((m) => (m.komisi = isiSemua))" />
            </div>
            <div class="daftar">
              <div v-for="m in form.menu" :key="m.id" class="baris">
                <span class="nama">{{ m.nama }} <small class="hint">{{ rp(m.harga) }}</small></span>
                <MoneyInput v-model="m.komisi" />
              </div>
            </div>
          </template>
        </template>
        <div class="sw">
          <ToggleSwitch v-model="form.tanpaTiket" :true-value="false" :false-value="true" input-id="tiket" />
          <label for="tiket">Cetak tiket dapur</label>
        </div>
        <small v-if="form.tanpaTiket" class="hint">
          Pesanan dan pembatalan hanya masuk ke HP tenant. Pastikan akun tenant sudah login di aplikasi Android. Struk kasir tetap dicetak.
        </small>
        <label v-if="!form.tanpaTiket">Printer tiket dapur</label>
        <Select
          v-if="!form.tanpaTiket"
          v-model="form.printerId"
          :options="printer"
          option-label="nama"
          option-value="id"
          show-clear
          placeholder="Tanpa printer (dicetak di kasir)"
          fluid
        />
        <label>Warna kartu di kasir</label>
        <div class="warna">
          <button type="button" class="swatch kosong" :class="{ on: !form.warna }" title="Tanpa warna" @click="form.warna = ''"><i class="pi pi-ban" /></button>
          <button
            v-for="w in WARNA"
            :key="w"
            type="button"
            class="swatch"
            :class="{ on: form.warna === w }"
            :style="{ background: w }"
            :aria-label="`Warna ${w}`"
            @click="form.warna = w"
          />
        </div>
      </div>
      <template #footer>
        <Button label="Simpan" icon="pi pi-check" :disabled="!form?.nama.trim()" @click="simpan" />
      </template>
    </Dialog>
  </div>
</template>

<style scoped>
.gap {
  gap: 14px;
}
.box {
  padding: 14px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.hint {
  color: var(--p-text-muted-color);
}
.warna {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.swatch {
  width: 30px;
  height: 30px;
  border-radius: 50%;
  border: 2px solid transparent;
  outline: 2px solid transparent;
  outline-offset: 2px;
  cursor: pointer;
}
.swatch.on {
  outline-color: var(--p-text-color);
}
.swatch.kosong {
  background: var(--p-content-background);
  border-color: var(--p-content-border-color);
  color: var(--p-text-muted-color);
  display: grid;
  place-items: center;
}
.sw {
  display: flex;
  align-items: center;
  gap: 10px;
}
.semua {
  flex-wrap: wrap;
}
.sw label {
  font-weight: 500;
}
.daftar {
  display: flex;
  flex-direction: column;
  gap: 6px;
  max-height: 18rem;
  overflow-y: auto;
}
.baris {
  display: grid;
  grid-template-columns: 1fr 8rem;
  align-items: center;
  gap: 8px;
}
.nama {
  overflow: hidden;
  text-overflow: ellipsis;
}
</style>
