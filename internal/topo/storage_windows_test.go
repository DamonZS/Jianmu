//go:build windows

package topo

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/DamonZS/Jianmu/internal/appdir"
)

func TestWindowsStoreUsesAppdirConfig(t *testing.T) {
	s := openSecretStore().(*dpapiStore)
	if filepath.Dir(s.path) != appdir.Config() {
		t.Fatalf("store path %q is not in %q", s.path, appdir.Config())
	}
	if filepath.Base(s.path) != "topo-auth.bin" {
		t.Fatalf("store file %q", s.path)
	}
}

func TestDPAPIStoreRoundTrip(t *testing.T) {
	s := openSecretStore().(*dpapiStore)
	defer s.Delete()
	want := []byte(`{"dpop_key":"test","account":{"id":1,"name":"test"}}`)
	if err := s.Save(want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.Load()
	if err != nil || !ok {
		t.Fatalf("load: %v %v", ok, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("round trip %q", got)
	}
	if err := s.Delete(); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Load(); err != nil || ok {
		t.Fatalf("after delete: %v %v", ok, err)
	}
}
