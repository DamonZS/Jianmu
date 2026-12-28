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
	"io/fs"
	"net/http"
	"os"
	pathpkg "path"
	"path/filepath"
	"strings"
	"time"

	"github.com/DamonZS/Jianmu/internal/appdir"
	"github.com/DamonZS/Jianmu/internal/netproxy"
	"github.com/DamonZS/Jianmu/internal/proc"
	"github.com/DamonZS/Jianmu/internal/source"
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
		return target, brandConsole(target)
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
	if err := brandConsole(tmp); err != nil {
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

func brandConsole(dir string) error {
	const installed = ".jianmu-ui-1"
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if _, err := root.Stat(installed); err == nil {
		return nil
	}
	if err := root.MkdirAll("public", 0o755); err != nil {
		return err
	}
	for _, name := range []string{"favicon.png", "logo.png", "apple-touch-icon.png", "icon-512.png"} {
		data, err := files.ReadFile("brand/" + name)
		if err != nil {
			return err
		}
		if err := root.WriteFile("public/"+name, data, 0o644); err != nil {
			return err
		}
	}
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if name == "node_modules" || name == ".next/server/app/api" {
				return fs.SkipDir
			}
			return nil
		}
		if !consoleUIFile(name) {
			return nil
		}
		data, err := root.ReadFile(name)
		if err != nil {
			return err
		}
		text := string(data)
		labels := consoleLabels
		if strings.Contains(name, "zh-TW") || strings.Contains(name, "yue-Hant") {
			labels = traditionalLabels
		}
		if branded := labels.Replace(text); branded != text {
			return root.WriteFile(name, []byte(branded), 0o644)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return root.WriteFile(installed, nil, 0o644)
}

func consoleUIFile(name string) bool {
	switch pathpkg.Ext(name) {
	case ".js":
		return strings.HasPrefix(name, ".next/static/chunks/") || strings.HasPrefix(name, ".next/server/chunks/ssr/")
	case ".html", ".rsc":
		return strings.HasPrefix(name, ".next/server/app/") || strings.HasPrefix(name, ".next/server/pages/") ||
			strings.HasPrefix(name, ".next/server/route-cache/APP_PAGE/")
	}
	return name == "public/manifest.json"
}

var (
	consoleLabels     = consoleText("记忆操作", "标记为失效")
	traditionalLabels = consoleText("記憶操作", "標記為失效")
)

func consoleText(actions, invalidate string) *strings.Replacer {
	pairs := []string{
		"https://github.com/vectorize-io/hindsight", "https://github.com/DamonZS/Jianmu",
		`>GitHub</span>`, `>Jianmu</span>`, `"GitHub"`, `"Jianmu"`,
		`"hindsight.ai"`, `"toporeduce.cn"`,
		"hindsight-constellation.svg", "jianmu-constellation.svg",
		`"hindsight-wrapped-`, `"jianmu-wrapped-`,
		"Hindsight Control Plane", "Jianmu · Pangu Memory",
		"Hindsight Cloud", "Cloud",
		"Hindsight API v${", "Memory API v${", "Hindsight v${", "Memory API v${",
		"sectionHindsight", "sectionHindsight", "Hindsight", "Jianmu",
		`"Wrapped {year}`, `"Jianmu Wrapped {year}`,
	}
	for _, quote := range []string{`"`, `\"`} {
		label := "curationActions" + quote + ":" + quote
		button := "curationInvalidate" + quote + ":" + quote
		pairs = append(pairs, label+"整理", label+actions, button+"失效", button+invalidate, button+"使失效", button+invalidate)
	}
	return strings.NewReplacer(pairs...)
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
	data, err := npmArchive(ctx, consoleBase, consoleSum, consoleMaxSize)
	if err != nil {
		return err
	}
	return extractPackage(bytes.NewReader(data), dir, "package/standalone/")
}

func npmArchive(ctx context.Context, url, sum string, limit int64) ([]byte, error) {
	urls := []string{url}
	if path, ok := strings.CutPrefix(url, "https://registry.npmjs.org/"); ok {
		urls = orderedSources(url, source.NPMMirror+"/"+path)
	}
	var err error
	for _, address := range urls {
		var data []byte
		data, err = fetchArchive(ctx, address, sum, limit)
		if err == nil || ctx.Err() != nil {
			return data, err
		}
	}
	return nil, err
}

func fetchArchive(ctx context.Context, url, want string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(netproxy.Downloads(ctx), 75*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("downloading memory package: %s", res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("memory package exceeds %d bytes", limit)
	}
	sum := sha512.Sum512(data)
	if base64.StdEncoding.EncodeToString(sum[:]) != want {
		return nil, errors.New("memory package checksum mismatch")
	}
	return data, nil
}

func extractPackage(r io.Reader, dir, prefix string) error {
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
		rel, ok := packagePath(h.Name, prefix)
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

func packagePath(name, prefix string) (string, bool) {
	name = strings.TrimPrefix(name, "./")
	rel, ok := strings.CutPrefix(name, prefix)
	if !ok {
		return "", false
	}
	clean := pathpkg.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || pathpkg.IsAbs(clean) {
		return "", false
	}
	return clean, true
}
