//go:build darwin

package topo

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/DamonZS/Jianmu/internal/proc"
)

const (
	keychainService = "cn.toporeduce.jianmu.topo"
	keychainAccount = "auth"
)

type keychainStore struct{}

func openSecretStore() secretStore { return keychainStore{} }

func keychain(args ...string) ([]byte, error) {
	return keychainStdin("", args...)
}

func keychainStdin(input string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := proc.CommandContext(ctx, "/usr/bin/security", args...)
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			// security prints errSecItemNotFound as exit status 44.
			if exit.ExitCode() == 44 || strings.Contains(strings.ToLower(stderr.String()), "could not be found") {
				return nil, errNoSecret
			}
		}
		return nil, fmt.Errorf("topo: macOS keychain %s: %w", args[0], err)
	}
	return out, nil
}

var errNoSecret = errors.New("topo: no keychain item")

func (keychainStore) Load() ([]byte, bool, error) {
	out, err := keychain("find-generic-password", "-s", keychainService, "-a", keychainAccount, "-w")
	if errors.Is(err, errNoSecret) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSuffix(string(out), "\n"))
	if err != nil {
		return nil, false, err
	}
	return data, true, nil
}

func (keychainStore) Save(data []byte) error {
	_, err := keychainStdin(keychainAddInput(keychainService, keychainAccount, data), keychainAddArgs()...)
	return err
}

func (keychainStore) Delete() error {
	_, err := keychain("delete-generic-password", "-s", keychainService, "-a", keychainAccount)
	if errors.Is(err, errNoSecret) {
		return nil
	}
	return err
}
