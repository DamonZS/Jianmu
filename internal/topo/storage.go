package topo

import (
	"encoding/base64"
	"sync"
)

// Load reports false when nothing is stored; an error means unknown, not absent.
type secretStore interface {
	Load() ([]byte, bool, error)
	Save([]byte) error
	Delete() error
}

type memStore struct {
	mu   sync.Mutex
	data []byte
}

// security -i keeps the blob off the command line, where ps would show it.
func keychainAddArgs() []string { return []string{"-i"} }

func keychainAddInput(service, account string, blob []byte) string {
	return "add-generic-password -U -s " + service + " -a " + account +
		" -w " + base64.StdEncoding.EncodeToString(blob) + "\n"
}

func (m *memStore) Load() ([]byte, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data == nil {
		return nil, false, nil
	}
	return append([]byte(nil), m.data...), true, nil
}

func (m *memStore) Save(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data = append([]byte(nil), data...)
	return nil
}

func (m *memStore) Delete() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data = nil
	return nil
}
