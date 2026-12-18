//go:build !windows && !darwin && !linux

package topo

func openSecretStore() secretStore { return &memStore{} }
