package services

import (
	"testing"

	"warkop/internal/types"
	"warkop/internal/utils"
)

func TestBolehTutupShift(t *testing.T) {
	for _, tc := range []struct {
		uid  int64
		role types.Role
		want bool
	}{
		{7, types.RoleKasir, true},
		{8, types.RoleKasir, false},
		{8, types.RoleOwner, true},
	} {
		if got := bolehTutupShift(&utils.JWTPayload{UserID: tc.uid, Role: tc.role}, 7); got != tc.want {
			t.Errorf("uid=%d role=%s: got %v", tc.uid, tc.role, got)
		}
	}
}
