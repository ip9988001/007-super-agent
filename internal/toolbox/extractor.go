package toolbox

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// ensureFull7z 提供「完整 7z.exe + 7z.dll」（支持 rar/7z/zip）：
//   - 系统已装完整 7z/7za 时 findSevenZip(false) 直接返回；
//   - 否则下载我们自己 Release 的 runtime-7zip 安装包（7z2501-x64.exe，SHA-256 校验），
//     用 007 安装器自带的 7zr.exe 把它（7z SFX）解到 <root>/.extractors/7z-full，
//     不运行安装器、不写注册表、不需要管理员。
func (m *Manager) ensureFull7z(ctx context.Context) (string, error) {
	fullDir := filepath.Join(m.Root, ".extractors", "7z-full")
	if p := filepath.Join(fullDir, "7z.exe"); isFile(p) && isFile(filepath.Join(fullDir, "7z.dll")) {
		return p, nil
	}
	item := m.itemByID("runtime-7zip")
	if item == nil {
		return "", fmt.Errorf("清单中找不到 runtime-7zip（7-Zip 安装包）")
	}
	tmpDir := filepath.Join(m.Root, ".extractors", fmt.Sprintf("full7z-%d", time.Now().UnixNano()))
	defer os.RemoveAll(tmpDir)
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return "", err
	}
	dlZip := filepath.Join(tmpDir, "runtime-7zip.zip")
	if err := m.downloadFile(ctx, *item, dlZip, func(Event) {}); err != nil {
		return "", fmt.Errorf("下载 7-Zip 安装包失败：%v", err)
	}
	outer := filepath.Join(tmpDir, "outer")
	if err := extractZipTo(dlZip, outer); err != nil {
		return "", fmt.Errorf("解压 7-Zip 安装包外层失败：%v", err)
	}
	installer := findPrimary(outer, []string{item.Original, "7z2501-x64.exe"})
	if installer == "" {
		return "", fmt.Errorf("7-Zip 安装包中未找到 %s", item.Original)
	}
	// 7-Zip 安装器本身是 7z SFX（偏移 36864，Type=7z），可用 7zr 直接解出 7z.exe/7z.dll。
	extractor := findSevenZip(true)
	if extractor == "" {
		return "", fmt.Errorf("缺少 7zr.exe（007 安装器会放到 tools\\bin），无法解出 7-Zip 完整组件")
	}
	_ = os.RemoveAll(fullDir)
	if err := os.MkdirAll(fullDir, 0o755); err != nil {
		return "", err
	}
	if err := runExtractCmd(ctx, extractor, "x", "-y", "-o"+fullDir, installer); err != nil {
		return "", fmt.Errorf("解出 7-Zip 完整组件失败：%v", err)
	}
	if p := filepath.Join(fullDir, "7z.exe"); isFile(p) {
		return p, nil
	}
	if p := findPrimary(fullDir, []string{"7z.exe"}); p != "" {
		return p, nil
	}
	return "", fmt.Errorf("7-Zip 安装包中未找到 7z.exe")
}

// extract7zArchive 解压 .7z：系统 7zr/7z/tar → 失败时回退到 Release 里的完整 7-Zip。
func (m *Manager) extract7zArchive(ctx context.Context, archive, destDir string) error {
	err := extract7zTo(ctx, archive, destDir)
	if err == nil {
		return nil
	}
	z, zerr := m.ensureFull7z(ctx)
	if zerr != nil {
		return fmt.Errorf("解压 7z 失败（%v；补充解压器失败：%v）", err, zerr)
	}
	if err := runExtractCmd(ctx, z, "x", "-y", "-o"+destDir, archive); err != nil {
		return fmt.Errorf("解压 7z 失败：%v", err)
	}
	return nil
}

// extractRarArchive 解压 .rar：先试系统 7z/7za，失败回退到 Release 的完整 7-Zip（7z.exe + 7z.dll 支持 RAR）。
func (m *Manager) extractRarArchive(ctx context.Context, archive, destDir string) error {
	if z := findSevenZip(false); z != "" {
		if err := runExtractCmd(ctx, z, "x", "-y", "-o"+destDir, archive); err == nil {
			return nil
		}
	}
	full, err := m.ensureFull7z(ctx)
	if err != nil {
		return fmt.Errorf("解压 rar 失败：%v", err)
	}
	if err := runExtractCmd(ctx, full, "x", "-y", "-o"+destDir, archive); err != nil {
		return fmt.Errorf("解压 rar 失败：%v", err)
	}
	return nil
}
