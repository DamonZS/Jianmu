package hindsight

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	pathpkg "path"
	"path/filepath"
	"strings"

	"github.com/DamonZS/Jianmu/internal/appdir"
	"github.com/DamonZS/Jianmu/internal/proc"
)

const (
	consoleVersion = "1.4.1"
	consoleURL     = "https://registry.npmjs.org/@vectorize-io/hindsight-control-plane/-/hindsight-control-plane-" + consoleVersion + ".tgz"
	consoleSHA512  = "wQlGyzNGQkz8R6BNZtwsvvBlq0JsBlFQs6HL59uV/Sp++DsOH0U1q7Ms4zRNwYjyChcTdhCX7UEzVxDCQaIXmA=="
	consoleMaxSize = 256 << 20
)

var (
	consoleBase = consoleURL
	consoleSum  = consoleSHA512
)

func stageConsole(ctx context.Context) (string, error) {
	parent := appdir.Join(appdir.Cache(), "hindsight-console")
	target := appdir.Join(parent, consoleVersion)
	if consoleFilesReady(target) {
		return target, nil
	}
	if proc.Isolated() {
		return "", errors.New("Hindsight console installation disabled in the test sandbox")
	}
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(parent, ".staging-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	if err := downloadConsole(ctx, tmp); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, target); err != nil {
		if consoleFilesReady(target) {
			return target, nil
		}
		return "", err
	}
	return target, nil
}

func consoleFilesReady(dir string) bool {
	for _, name := range []string{
		"server.js",
		".next/static",
		"node_modules/next/package.json",
	} {
		fi, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil || (name == ".next/static" && !fi.IsDir()) || (name != ".next/static" && fi.IsDir()) {
			return false
		}
	}
	return true
}

func downloadConsole(ctx context.Context, dir string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, consoleBase, nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("downloading Hindsight console %s: %s", consoleVersion, res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, consoleMaxSize+1))
	if err != nil {
		return err
	}
	if len(data) > consoleMaxSize {
		return fmt.Errorf("Hindsight console %s is larger than %d bytes", consoleVersion, consoleMaxSize)
	}
	sum := sha512.Sum512(data)
	if got := base64.StdEncoding.EncodeToString(sum[:]); got != consoleSum {
		return fmt.Errorf("Hindsight console %s has sha512 %s, not %s", consoleVersion, got, consoleSum)
	}
	return extractConsole(bytes.NewReader(data), dir)
}

func extractConsole(r io.Reader, dir string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer gz.Close()
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		rel, ok := consolePath(h.Name)
		if !ok {
			continue
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(rel, 0o755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := root.MkdirAll(pathpkg.Dir(rel), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(0o644)
			if h.Mode&0o111 != 0 {
				mode = 0o755
			}
			f, err := root.OpenFile(rel, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			cerr := f.Close()
			if err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		}
	}
}

func consolePath(name string) (string, bool) {
	name = strings.TrimPrefix(name, "./")
	if !strings.HasPrefix(name, "package/standalone/") {
		return "", false
	}
	rel := strings.TrimPrefix(name, "package/standalone/")
	clean := pathpkg.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || pathpkg.IsAbs(clean) {
		return "", false
	}
	return clean, true
}
