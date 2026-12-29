package toolbox

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// extractZipTo 安全解压 zip 到 destDir（防路径穿越/绝对路径，限制总体积）。
func extractZipTo(zipPath, destDir string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("打开 zip 失败：%v", err)
	}
	defer r.Close()
	const maxExtracted = int64(4 << 30) // 4GB（Ghidra 解压后较大）
	const maxFiles = 200000
	var total int64
	count := 0
	cleanDest := filepath.Clean(destDir)
	if err := os.MkdirAll(cleanDest, 0o755); err != nil {
		return err
	}
	for _, f := range r.File {
		count++
		if count > maxFiles {
			return fmt.Errorf("zip 文件数量过多（>%d）", maxFiles)
		}
		name := strings.ReplaceAll(f.Name, "\\", "/")
		if strings.HasPrefix(name, "/") || filepath.IsAbs(name) || filepath.VolumeName(name) != "" {
			return fmt.Errorf("zip 包含非法绝对路径：%q", f.Name)
		}
		clean := filepath.Clean(filepath.FromSlash(name))
		if clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
			return fmt.Errorf("zip 包含路径穿越：%q", f.Name)
		}
		target := filepath.Join(cleanDest, clean)
		rel, rerr := filepath.Rel(cleanDest, target)
		if rerr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return fmt.Errorf("zip 条目越出目标目录：%q", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		mode := f.Mode()
		if mode.Perm() == 0 {
			mode = 0o644
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode.Perm())
		if err != nil {
			rc.Close()
			return err
		}
		n, cerr := io.Copy(out, io.LimitReader(rc, maxExtracted-total+1))
		total += n
		rc.Close()
		out.Close()
		if cerr != nil {
			return cerr
		}
		if total > maxExtracted {
			return fmt.Errorf("解压后体积超过上限（%d 字节）", maxExtracted)
		}
	}
	return nil
}

// findSevenZip 查找 7z 解压器：优先 7zr/7z/7za（007 安装器自带 7zr.exe 在 tools\bin）。
func findSevenZip(allowMinimal bool) string {
	names := []string{"7z", "7za"}
	if allowMinimal {
		names = append([]string{"7zr"}, names...)
	}
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil && p != "" {
			return p
		}
	}
	for _, root := range knownToolRoots() {
		for _, n := range names {
			for _, sub := range []string{"bin", ""} {
				p := filepath.Join(root, sub, n+".exe")
				if isFile(p) {
					return p
				}
			}
		}
	}
	common := []string{
		`C:\Program Files\7-Zip\7z.exe`,
		`C:\Program Files (x86)\7-Zip\7z.exe`,
	}
	for _, p := range common {
		if isFile(p) {
			return p
		}
	}
	return ""
}

// runExtractCmd 运行解压命令并返回组合输出。
func runExtractCmd(ctx context.Context, bin string, args ...string) error {
	cctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v（%s）", err, truncate(strings.TrimSpace(string(out)), 240))
	}
	return nil
}

// extract7zTo 解压 .7z：优先 7zr/7z/7za，失败时回退 Windows tar.exe（bsdtar/libarchive）。
func extract7zTo(ctx context.Context, archive, destDir string) error {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	if bin := findSevenZip(true); bin != "" {
		if err := runExtractCmd(ctx, bin, "x", "-y", "-o"+destDir, archive); err == nil {
			return nil
		}
	}
	if tar := findTar(); tar != "" {
		if err := runExtractCmd(ctx, tar, "-xf", archive, "-C", destDir); err == nil {
			return nil
		}
	}
	return fmt.Errorf("解压 7z 失败：需要 7zr/7z（007 安装器自带 7zr 在 tools\\bin）或 tar.exe")
}

// extractRarTo 解压 .rar：Windows 自带 bsdtar（tar.exe）实测可解，回退完整 7z（7zr 不支持 rar）。
func extractRarTo(ctx context.Context, archive, destDir string) error {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	if tar := findTar(); tar != "" {
		if err := runExtractCmd(ctx, tar, "-xf", archive, "-C", destDir); err == nil {
			return nil
		}
	}
	if bin := findSevenZip(false); bin != "" {
		if err := runExtractCmd(ctx, bin, "x", "-y", "-o"+destDir, archive); err == nil {
			return nil
		}
	}
	return fmt.Errorf("解压 rar 失败：需要 Windows tar.exe（bsdtar）或完整 7-Zip；可先安装 7-Zip（工具配置箱可下载 7-Zip 安装包）")
}

func findTar() string {
	if runtime.GOOS == "windows" {
		sysRoot := strings.TrimSpace(os.Getenv("SystemRoot"))
		if sysRoot == "" {
			sysRoot = `C:\Windows`
		}
		p := filepath.Join(sysRoot, "System32", "tar.exe")
		if isFile(p) {
			return p
		}
	}
	if p, err := exec.LookPath("tar"); err == nil && p != "" {
		return p
	}
	return ""
}
