package alerts

import (
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

func TestClientReusesByPolicy(t *testing.T) {
	pub1 := client(domain.Alert{AllowLocal: false})
	pub2 := client(domain.Alert{AllowLocal: false})
	loc1 := client(domain.Alert{AllowLocal: true})
	loc2 := client(domain.Alert{AllowLocal: true})

	if pub1 == nil || loc1 == nil {
		t.Fatal("expected non-nil alert clients")
	}
	if pub1 != pub2 {
		t.Fatal("expected public alert client to be reused")
	}
	if loc1 != loc2 {
		t.Fatal("expected local alert client to be reused")
	}
	if pub1 == loc1 {
		t.Fatal("expected public and local alert clients to stay separate")
	}
}
