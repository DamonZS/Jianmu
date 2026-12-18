//go:build windows

package topo

import (
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"github.com/DamonZS/Jianmu/internal/appdir"
	"golang.org/x/sys/windows"
)

const topoEntropy = "toporeduce.jianmu.topo.v1"

// dpapiStore keeps the sign-in in a file encrypted for the current Windows
// user with DPAPI. Another user or machine can't open it.
type dpapiStore struct {
	path string
}

func openSecretStore() secretStore {
	return &dpapiStore{path: filepath.Join(appdir.Config(), "topo-auth.bin")}
}

func (s *dpapiStore) Load() ([]byte, bool, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	plain, err := cryptUnprotect(data)
	if err != nil {
		return nil, false, err
	}
	return plain, true, nil
}

func (s *dpapiStore) Save(data []byte) error {
	sealed, err := cryptProtect(data)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, sealed, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (s *dpapiStore) Delete() error {
	err := os.Remove(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func cryptProtect(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("topo: nothing to encrypt")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	entropy := []byte(topoEntropy)
	ent := windows.DataBlob{Size: uint32(len(entropy)), Data: &entropy[0]}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, &ent, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}

func cryptUnprotect(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("topo: empty stored sign-in")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	entropy := []byte(topoEntropy)
	ent := windows.DataBlob{Size: uint32(len(entropy)), Data: &entropy[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, &ent, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}
