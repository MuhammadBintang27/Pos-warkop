package services

import (
	"testing"
	"time"
)

func TestKeteranganSetor(t *testing.T) {
	a := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if got := keteranganSetor("Ayam", a, a); got != "Setoran tenant Ayam (01/12/2026)" {
		t.Error(got)
	}
	if got := keteranganSetor("Ayam", a, a.AddDate(0, 0, 6)); got != "Setoran tenant Ayam (01/12/2026 - 07/12/2026)" {
		t.Error(got)
	}
}
