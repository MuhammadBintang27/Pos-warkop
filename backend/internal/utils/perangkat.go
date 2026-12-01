package utils

import (
	"sort"
	"sync"
	"time"
)

// Perangkat: tablet/PC yang memanggil server lokal, untuk halaman pemantauan di PC kasir. Hanya di memori.
type Perangkat struct {
	IP       string    `json:"ip"`
	Nama     string    `json:"nama"` // pengguna yang login; kosong bila masih di halaman login
	Role     string    `json:"role"`
	Terakhir time.Time `json:"terakhir"`
}

var perangkat sync.Map // ip -> Perangkat

func CatatPerangkat(ip, nama, role string) {
	p := Perangkat{IP: ip, Nama: nama, Role: role, Terakhir: time.Now()}
	if lama, ok := perangkat.Load(ip); ok && nama == "" { // permintaan tanpa token (mis. status) tidak menghapus nama
		p.Nama, p.Role = lama.(Perangkat).Nama, lama.(Perangkat).Role
	}
	perangkat.Store(ip, p)
}

// DaftarPerangkat: yang terlihat dalam rentang sejak, urut IP; yang lebih lama dibuang.
func DaftarPerangkat(sejak time.Duration) []Perangkat {
	batas := time.Now().Add(-sejak)
	out := []Perangkat{}
	perangkat.Range(func(k, v any) bool {
		if p := v.(Perangkat); p.Terakhir.Before(batas) {
			perangkat.Delete(k)
		} else {
			out = append(out, p)
		}
		return true
	})
	sort.Slice(out, func(i, j int) bool { return out[i].IP < out[j].IP })
	return out
}
