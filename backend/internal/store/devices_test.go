package store

import (
	"context"
	"testing"
)

func TestDevicePairing(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	d, token, err := s.AddDevice(ctx, "Bhargava's iPhone")
	if err != nil || token == "" {
		t.Fatal(err)
	}
	got, err := s.DeviceByToken(ctx, token)
	if err != nil || got.ID != d.ID {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := s.DeviceByToken(ctx, "dev_wrong"); err != ErrNoDevice {
		t.Fatalf("wrong token accepted: %v", err)
	}
	if err := s.RemoveDevice(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeviceByToken(ctx, token); err != ErrNoDevice {
		t.Fatal("revoked device still works")
	}
}
