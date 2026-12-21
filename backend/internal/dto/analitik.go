package dto

import "time"

type AnalitikResponse struct {
	Dari             string            `json:"dari"`
	Sampai           string            `json:"sampai"`
	SebelumnyaDari   string            `json:"sebelumnyaDari"`
	SebelumnyaSampai string            `json:"sebelumnyaSampai"`
	Ringkasan        RingkasanPeriode  `json:"ringkasan"`
	Sebelumnya       RingkasanPeriode  `json:"sebelumnya"`
	Tren             []TrenHari        `json:"tren"`
	JamRamai         []JamRamai        `json:"jamRamai"`
	Kategori         []KategoriTotal   `json:"kategori"`
	Tenant           []TenantTotal     `json:"tenant"`
	Meja             []MejaTotal       `json:"meja"`
	Rombongan        []Rombongan       `json:"rombongan"`
	Karyawan         []KinerjaKaryawan `json:"karyawan"`
	Kasbon           []KasbonUmur      `json:"kasbon"`
	Stok             []StokNilai       `json:"stok"`
	KaburDaftar      []KaburBill       `json:"kaburDaftar"`
}

type KaburBill struct {
	PesananID int64      `json:"pesananId"`
	MejaNama  string     `json:"mejaNama"`
	AtasNama  string     `json:"atasNama"`
	Nilai     int        `json:"nilai"`
	Catatan   string     `json:"catatan"`
	DibuatAt  time.Time  `json:"dibuatAt"`
	GantungAt *time.Time `json:"gantungAt"`
	KaburAt   time.Time  `json:"kaburAt"`
	Oleh      string     `json:"oleh"` // owner yang menyatakan kabur
}

// RingkasanPeriode: laba memakai rumus yang sama dengan Laba Rugi (pendapatan = penjualan sendiri + komisi tenant).
type RingkasanPeriode struct {
	Omzet      int `json:"omzet"`
	Transaksi  int `json:"transaksi"`
	RataRata   int `json:"rataRata"`
	Pendapatan int `json:"pendapatan"`
	HPP        int `json:"hpp"`
	LabaKotor  int `json:"labaKotor"`
	LabaBersih int `json:"labaBersih"`
	Kabur      int `json:"kabur"` // kerugian bill kabur, sudah dikurangkan dari laba bersih
	Tamu
	BelanjaPerOrang int `json:"belanjaPerOrang"` // omzet bill yang tamunya diisi / tamu
}

// Tamu: bill meja lunas tanpa bill kabur. Isian tamu opsional, jadi BillTamu menunjukkan cakupannya.
type Tamu struct {
	Tamu      int `json:"tamu"`
	BillTamu  int `json:"billTamu"`  // bill meja yang tamunya diisi
	BillMeja  int `json:"billMeja"`  // semua bill meja
	OmzetTamu int `json:"omzetTamu"` // omzet bill yang tamunya diisi
}

type TrenHari struct {
	Tanggal    string `json:"tanggal"`
	Omzet      int    `json:"omzet"`
	Transaksi  int    `json:"transaksi"`
	Pendapatan int    `json:"pendapatan"`
	HPP        int    `json:"hpp"`   // termasuk bahan susut
	Biaya      int    `json:"biaya"` // pengeluaran operasional + gaji
	LabaKotor  int    `json:"labaKotor"`
	Kabur      int    `json:"kabur"`
	LabaBersih int    `json:"labaBersih"`
	Tamu
}

type JamRamai struct {
	Hari  int `json:"hari"` // 0 = Senin
	Jam   int `json:"jam"`
	Bill  int `json:"bill"`
	Omzet int `json:"omzet"`
	Tamu  int `json:"tamu"`
}

// Rombongan: berapa bill meja dengan jumlah tamu tertentu.
type Rombongan struct {
	Orang int `json:"orang"`
	Bill  int `json:"bill"`
}

type KategoriTotal struct {
	Nama  string `json:"nama"`
	Qty   int    `json:"qty"`
	Total int    `json:"total"` // sebelum diskon bill
}

type TenantTotal struct {
	Nama  string `json:"nama"`
	Bill  int    `json:"bill"`
	Qty   int    `json:"qty"`
	Total int    `json:"total"` // sebelum diskon bill
}

// MejaTotal: bill lunas per meja; Nama kosong = bawa pulang.
type MejaTotal struct {
	Nama  string `json:"nama"`
	Area  string `json:"area"`
	Bill  int    `json:"bill"`
	Omzet int    `json:"omzet"` // uang yang diterima (setelah diskon)
	Tamu
}

type KinerjaKaryawan struct {
	UserID       int64  `json:"userId"`
	Nama         string `json:"nama"`
	Role         string `json:"role"`
	BillDibuat   int    `json:"billDibuat"`
	NilaiDibuat  int    `json:"nilaiDibuat"`
	BillDibayar  int    `json:"billDibayar"`
	NilaiDibayar int    `json:"nilaiDibayar"`
	Diskon       int    `json:"diskon"` // diskon pada bill yang pembayarannya dia terima
	BatalQty     int    `json:"batalQty"`
	BatalNilai   int    `json:"batalNilai"`
	Shift        int    `json:"shift"`
	SelisihKas   int    `json:"selisihKas"` // kas dihitung - kas sistem, total shift yang dia buka
	BillMeja     int    `json:"billMeja"`   // bill meja lunas yang dia buat
	BillTamu     int    `json:"billTamu"`   // yang jumlah tamunya diisi
}

type KasbonUmur struct {
	ID       int64      `json:"id"`
	Nama     string     `json:"nama"`
	Telp     string     `json:"telp"`
	Sisa     int        `json:"sisa"`
	Tertua   *time.Time `json:"tertua"` // kasbon tertua yang belum tertutup cicilan (FIFO)
	UmurHari int        `json:"umurHari"`
}

type StokNilai struct {
	ID         int64  `json:"id"`
	Nama       string `json:"nama"`
	Satuan     string `json:"satuan"`
	Stok       int    `json:"stok"`
	Nilai      int    `json:"nilai"`
	SusutQty   int    `json:"susutQty"`
	SusutNilai int    `json:"susutNilai"`
}
