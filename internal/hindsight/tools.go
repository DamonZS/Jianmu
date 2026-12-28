package hindsight

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/DamonZS/Jianmu/internal/netproxy"
	"github.com/DamonZS/Jianmu/internal/pii"
	"github.com/DamonZS/Jianmu/internal/proc"
	"github.com/DamonZS/Jianmu/internal/source"
)

type pinnedFile struct {
	name string
	size int64
	sha  string
}

const nodeVersion = "v22.24.0"
const uvVersion = "0.11.19"

var nodeArchives = map[string]pinnedFile{
	"windows/amd64": {"win-x64.zip", 35732120, "4263b6f719b291ceec663d4416100e745429f3981e76eb97d362409e635e3366"},
	"windows/arm64": {"win-arm64.zip", 31377385, "05f458a6f16a9f035b1ee8e007416892b081fc3e3ce89f8f60feba99a8efae61"},
	"linux/amd64":   {"linux-x64.tar.gz", 56917695, "041b90ba23e6cdf953295aa9eb437e4eba1e161eb492d52b63c1860ae428a463"},
	"linux/arm64":   {"linux-arm64.tar.gz", 56725471, "c43161714546e5d65752727747aa2cec49248b03429bc26d406a8c1b097cee85"},
	"darwin/amd64":  {"darwin-x64.tar.gz", 51311203, "c31d8e8e0312aa534472f9bbc08745cc00df11ec32038a29a52c34a486478741"},
	"darwin/arm64":  {"darwin-arm64.tar.gz", 50034294, "3c50870c74752340f1413be9b5005f1b1d71dbbe8e1a890a9425568614a75b5b"},
}

var uvArchives = map[string]pinnedFile{
	"windows/amd64": {"d4/43/f374fad7ad94e4a8c47cf09f00d803c76c6cc7f225668c41f4e2fb5de000/uv-0.11.19-py3-none-win_amd64.whl", 25143888, "480fc34a8d0967af6a90b3f99a6e5687cd5c6e29528de96bec04d6e305a59363"},
	"windows/arm64": {"18/98/d2db53ae036528b0a9407529ef175ee200b01f626c9c160978784c8af870/uv-0.11.19-py3-none-win_arm64.whl", 23601290, "50e4d4796ca1a6da359a4f723a0fea86640c381d3ff4fa759a41badd7cb52dee"},
	"linux/amd64":   {"5a/74/2bd8b51e1d76210fd424ae55ec3f34ded5a10eeff3dd38aeb03c816a0af2/uv-0.11.19-py3-none-manylinux_2_17_x86_64.manylinux2014_x86_64.whl", 24872664, "731d9fab8db5d41590af64236d03f8069c8da665fd0f9493b85985f19c86cd90"},
	"linux/arm64":   {"7b/93/109b5ee6678f54492f94fdef74149643eaa1f2f4716906a2a10816b31247/uv-0.11.19-py3-none-manylinux_2_17_aarch64.manylinux2014_aarch64.musllinux_1_1_aarch64.whl", 23518832, "7222f45b5541551057bfc2e3021f113800704f665c119fdf3ea700c6c4859b21"},
	"darwin/amd64":  {"fd/ed/3aefe4a4ca4ac9204c6745670dbe12f4add69194d40f5abd1c7bd45ba9af/uv-0.11.19-py3-none-macosx_10_12_x86_64.whl", 23183211, "a98495b9dd67287d8c1a0786f98cb037a50f0ee6c3d648572edaa7137aabc277"},
	"darwin/arm64":  {"5b/eb/5d1469f9e709d56066f292978711fbf1f805b7fb46f901d3c1f260fd9908/uv-0.11.19-py3-none-macosx_11_0_arm64.whl", 21754003, "7fdd881cd6d80782afcf8c1d446dd15a42985167fd812b763d38ba1e4a8d944d"},
}

func (cfg Config) tool(ctx context.Context, dir, name string) string {
	cfg.preparing(name, nil)
	if path := proc.FindTool(name); usableTool(ctx, name, path) {
		return path
	}
	platform := runtime.GOOS + "/" + runtime.GOARCH
	archive := nodeArchives[platform]
	version := nodeVersion
	suffix := nodeVersion + "/node-" + nodeVersion + "-" + archive.name
	official, mirror := "https://nodejs.org/dist/", "https://npmmirror.com/mirrors/node/"
	if name == "uvx" {
		version, archive = uvVersion, uvArchives[platform]
		suffix = archive.name
		official, mirror = "https://files.pythonhosted.org/packages/", "https://pypi.tuna.tsinghua.edu.cn/packages/"
	}
	bin := filepath.Join(dir, "tools", name+"-"+version)
	path := filepath.Join(bin, name)
	if runtime.GOOS == "windows" {
		path += ".exe"
	}
	if usableTool(ctx, name, path) {
		return path
	}
	if archive.size == 0 || proc.Isolated() || os.MkdirAll(bin, 0o700) != nil {
		return ""
	}
	progress := &downloadProgress{total: archive.size}
	cfg.preparing(name, progress)
	file := filepath.Join(bin, filepath.Base(suffix))
	if !archive.download(ctx, file, orderedSources(official, mirror), suffix, progress) {
		return ""
	}
	defer os.Remove(file)
	if err := extractTools(file, bin); err != nil || !usableTool(ctx, name, path) {
		return ""
	}
	return path
}

func usableTool(ctx context.Context, name, path string) bool {
	if path == "" {
		return false
	}
	probe, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := proc.CommandContext(probe, path, "--version").Output()
	if err != nil {
		return false
	}
	if name == "uvx" {
		return strings.HasPrefix(string(out), "uvx ")
	}
	major, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(string(out)), "v"), ".")
	version, err := strconv.Atoi(major)
	return err == nil && version >= 22
}

func orderedSources(official, mirror string) []string {
	if source.China() {
		return []string{mirror, official}
	}
	return []string{official, mirror}
}

func (file pinnedFile) download(ctx context.Context, target string, hosts []string, suffix string, progress *downloadProgress) bool {
	ctx = netproxy.Downloads(ctx)
	for index, host := range hosts {
		if ctx.Err() != nil {
			break
		}
		if pii.Fetch(ctx, host+suffix, target, file.size, file.sha, &progress.current) == nil {
			hosts[0], hosts[index] = host, hosts[0]
			return true
		}
	}
	return false
}

func extractTools(path, bin string) error {
	if strings.HasSuffix(path, ".tar.gz") {
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()
		stream, err := gzip.NewReader(file)
		if err != nil {
			return err
		}
		defer stream.Close()
		reader := tar.NewReader(stream)
		for {
			entry, err := reader.Next()
			if err != nil {
				return err
			}
			if entry.Typeflag == tar.TypeReg && strings.HasSuffix(entry.Name, "/bin/node") {
				return writeTool(bin, "node", reader)
			}
		}
	}
	reader, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer reader.Close()
	for _, entry := range reader.File {
		name := filepath.Base(entry.Name)
		switch name {
		case "node.exe", "uv", "uv.exe", "uvx", "uvx.exe":
			stream, err := entry.Open()
			if err != nil {
				return err
			}
			err = writeTool(bin, name, stream)
			stream.Close()
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func writeTool(bin, name string, src io.Reader) error {
	file, err := os.CreateTemp(bin, ".tool-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = io.Copy(file, src)
	closed := file.Close()
	if err != nil {
		return err
	}
	if closed != nil {
		return closed
	}
	if err := os.Chmod(file.Name(), 0o755); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(bin, name))
}
