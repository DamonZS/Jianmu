package gui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var cursorUpdateURL = "https://api2.cursor.sh/updates/api/update/"

func cursorInstaller(ctx context.Context, goos, arch string) (string, error) {
	if arch == "amd64" {
		arch = "x64"
	}
	platform := map[string]string{"windows": "win32-" + arch + "-user", "darwin": "darwin-" + arch, "linux": "linux-" + arch}[goos]
	if platform == "" || arch != "x64" && arch != "arm64" {
		return "", fmt.Errorf("Cursor Private Inference: unsupported platform %s/%s", goos, arch)
	}
	if platform == "darwin-x64" {
		platform = "darwin"
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cursorUpdateURL+platform+"/cursor-local/0.0.0/manual-check/stable", nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Cursor Private Inference: %s", resp.Status)
	}
	var release struct{ URL string }
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&release); err != nil {
		return "", err
	}
	return cursorInstallerURL(release.URL, goos)
}

func cursorInstallerURL(raw, goos string) (string, error) {
	link, err := url.Parse(raw)
	if err != nil || link.Scheme != "https" || link.Host != "downloads.cursor.com" || link.User != nil || !strings.HasPrefix(link.Path, "/local-mode/") {
		return "", errors.New("invalid Cursor Private Inference download address")
	}
	if !strings.HasSuffix(link.Path, map[string]string{"windows": ".exe", "darwin": ".zip", "linux": ".AppImage.zsync"}[goos]) {
		return "", errors.New("unexpected Cursor Private Inference download format")
	}
	switch goos {
	case "darwin":
		link.Path = strings.TrimSuffix(link.Path, ".zip") + ".dmg"
	case "linux":
		link.Path = strings.TrimSuffix(link.Path, ".zsync")
	}
	return link.String(), nil
}
