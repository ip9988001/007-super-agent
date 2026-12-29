// FileCache 是跨任务读缓存（007 三点对齐第 3 点，方案 A：磁盘持久缓存）：
// 同一个文件被不同任务反复读时，第一次读完把压缩输出存盘，以后任务
// 读到没变过的文件直接用缓存、不跑工具、不进 LLM 轮次。
//
// 两条硬要求（报告里的前提，缺一条都不行）：
//  1. 缓存里存的是压缩后的内容本身，不是占位行——新任务的 history 里
//     没有旧内容，只给一个“没变”的占位，模型手里就没有内容，还得重读。
//  2. 查缓存必须在执行之前——现行单任务缓存查在执行之后，命中也省不掉
//     工具调用；这里在 Run 循环里调工具之前先查，命中直接跳过执行。
//
// 命中条件 = mtimeNano + size + sha256 三者全对。命中前读盘算 sha256：
// 读盘 + 哈希只要几毫秒，换回来的是不跑工具、不进 LLM 轮次；省的是
// LLM token 和工具调用，不是磁盘 I/O。
// 凭证路径永不缓存（data/credentials/、文件名含 token/key/secret/passwd
// 其中之一）；缓存文件本身 0600 权限。
// Load 失败（不存在、损坏）当成空缓存继续跑，绝不让任务因为缓存起不来
// 而失败；Save 失败只记日志。
package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// FileCacheMaxEntries 是缓存最多留几条。
	FileCacheMaxEntries = 200
	// FileCacheMaxBytes 是缓存内容总字节上限（5MB）。
	FileCacheMaxBytes = 5 * 1024 * 1024
	// FileCacheMaxAge 是条目多久没用就懒清理（30 天）。
	FileCacheMaxAge = 30 * 24 * time.Hour
	// fileCacheMaxEntryBytes 是单条压缩内容上限（24KB，与 ctxread 输出封顶一致）。
	// 读工具的输出天生 ≤24KB；超了说明不是压缩输出，不缓存（正确性不受影响）。
	fileCacheMaxEntryBytes = 24 * 1024
)

// persistentCacheEntry 是一条跨任务读缓存：文件指纹 + 压缩后的读输出本身。
type persistentCacheEntry struct {
	MTimeNano  int64     `json:"mtimeNano"`
	Size       int64     `json:"size"`
	SHA256     string    `json:"sha256"`
	Compressed string    `json:"compressed"` // 读工具的完整 stdout（压缩输出，一般 ≤24KB）
	SavedAt    time.Time `json:"savedAt"`
	LastUsed   time.Time `json:"lastUsed"`
	TaskID     string    `json:"taskID"`
}

// FileCache 是磁盘持久的跨任务读缓存。entries 只在内存里改，
// 每次 Store 后立即原子落盘；Load 时读盘并懒清理。
// 007 派单是串行的，但 Run 是否可能并发没核实过，加一把锁兜底。
type FileCache struct {
	mu      sync.Mutex
	path    string // 缓存文件，如 data/cache/file-read-cache.json
	entries map[string]*persistentCacheEntry
}

// LoadFileCache 从磁盘读缓存文件；文件不存在、损坏、格式不对都当成空缓存，
// 只记日志、绝不报错。读盘时顺手懒清理：删掉 30 天没用的条目、
// 删掉文件已不存在的条目。
func LoadFileCache(path string) *FileCache {
	c := &FileCache{path: path, entries: map[string]*persistentCacheEntry{}}
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("filecache: 读缓存文件失败，当空缓存跑: %v", err)
		}
		return c
	}
	var raw map[string]*persistentCacheEntry
	if err := json.Unmarshal(data, &raw); err != nil {
		log.Printf("filecache: 缓存文件损坏，当空缓存跑: %v", err)
		return c
	}
	now := time.Now()
	for p, e := range raw {
		if e == nil || e.Compressed == "" {
			continue
		}
		if now.Sub(e.LastUsed) > FileCacheMaxAge {
			continue
		}
		if _, err := os.Stat(p); err != nil {
			continue
		}
		c.entries[p] = e
	}
	return c
}

// Path 返回缓存文件路径（测试用）。
func (c *FileCache) Path() string {
	if c == nil {
		return ""
	}
	return c.path
}

// Len 返回当前条目数（测试用）。
func (c *FileCache) Len() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

// Lookup 查缓存：命中返回压缩内容。命中条件 = mtimeNano + size + sha256
// 三者全对；任一不对就是不命中（走正常读，读完再 Store 覆盖旧条目）。
// 文件被删了 → 不命中，并把旧条目懒删掉（下次落盘时消失）。
func (c *FileCache) Lookup(path string) (string, bool) {
	if c == nil || neverCachePath(path) {
		return "", false
	}
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		c.mu.Lock()
		if _, ok := c.entries[path]; ok {
			delete(c.entries, path)
			c.saveLocked()
		}
		c.mu.Unlock()
		return "", false
	}
	sum, err := hashFile(path)
	if err != nil {
		return "", false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[path]
	if !ok {
		return "", false
	}
	if e.MTimeNano != fi.ModTime().UnixNano() || e.Size != fi.Size() || e.SHA256 != sum {
		return "", false
	}
	e.LastUsed = time.Now()
	return e.Compressed, true
}

// Store 把一次读的结果写进缓存：只存成功读到的非空 stdout；
// 凭证路径永不缓存；单条超 24KB 不缓存；超上限按 lastUsed 最旧淘汰；
// 写完立即落盘（Save）。任何一步失败只记日志、不报错——
// 缓存是加速手段，坏了就当不存在，任务照常跑。
func (c *FileCache) Store(path, compressed, taskID string) {
	if c == nil || compressed == "" || neverCachePath(path) {
		return
	}
	if len(compressed) > fileCacheMaxEntryBytes {
		return
	}
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return
	}
	sum, err := hashFile(path)
	if err != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	c.entries[path] = &persistentCacheEntry{
		MTimeNano: fi.ModTime().UnixNano(), Size: fi.Size(),
		SHA256: sum, Compressed: compressed,
		SavedAt: now, LastUsed: now, TaskID: taskID,
	}
	c.evictLocked()
	c.saveLocked()
}

// Save 原子写盘：写临时文件 + rename，0600 权限。失败只记日志。
func (c *FileCache) Save() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.saveLocked()
}

// saveLocked 是 Save 的持锁版；调用方必须已持有 c.mu。
func (c *FileCache) saveLocked() {
	if c.path == "" {
		return
	}
	data, err := json.Marshal(c.entries)
	if err != nil {
		log.Printf("filecache: 序列化缓存失败: %v", err)
		return
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
		log.Printf("filecache: 建缓存目录失败: %v", err)
		return
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		log.Printf("filecache: 写缓存临时文件失败: %v", err)
		return
	}
	if err := os.Rename(tmp, c.path); err != nil {
		log.Printf("filecache: 缓存落盘失败: %v", err)
		return
	}
	// 缓存里有文件内容（压缩后的），0600 与 reply.md 同口径。
	// rename 会保留临时文件的 0600，这里再确认一次。
	_ = os.Chmod(c.path, 0o600)
}

// evictLocked 按上限淘汰：条数超 200 或总字节超 5MB 时，
// 按 LastUsed 最旧的删，直到回到上限内。调用方必须已持有 c.mu。
func (c *FileCache) evictLocked() {
	for len(c.entries) > FileCacheMaxEntries || c.totalBytesLocked() > FileCacheMaxBytes {
		var oldest string
		var oldestTime time.Time
		for p, e := range c.entries {
			if oldest == "" || e.LastUsed.Before(oldestTime) {
				oldest, oldestTime = p, e.LastUsed
			}
		}
		if oldest == "" {
			return
		}
		delete(c.entries, oldest)
	}
}

// totalBytesLocked 返回所有条目压缩内容字节之和。调用方必须已持有 c.mu。
func (c *FileCache) totalBytesLocked() int {
	n := 0
	for _, e := range c.entries {
		n += len(e.Compressed)
	}
	return n
}

// hashFile 流式算文件 sha256（不把整个文件读进内存）。
func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// neverCachePath 判断某路径是否永不缓存：
//   - 路径里有 credentials 目录段（如 data/credentials/ 下的凭证文档）；
//   - 文件名按非字母数字切词后含 token、key、secret、passwd、password 之一。
//
// 用切词不用子串匹配，避免 keyboard.md 这类无辜文件被误伤。
func neverCachePath(path string) bool {
	lower := strings.ToLower(path)
	// 同时按 "/" 和 "\" 切段：Windows 路径（data\credentials\...）也要命中。
	for _, seg := range strings.FieldsFunc(lower, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == "credentials" {
			return true
		}
	}
	base := filepath.Base(lower)
	for _, tok := range strings.FieldsFunc(base, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	}) {
		switch tok {
		case "token", "key", "secret", "passwd", "password":
			return true
		}
	}
	return false
}

// tailLines 取末尾 n 行（与 executor.lastLines 同口径）：
// 供缓存命中时复现 StdoutTail（标准输出末尾 20 行）。
func tailLines(s string, n int) string {
	s = strings.TrimSuffix(s, "\n")
	lines := strings.Split(s, "\n")
	if len(lines) <= n {
		return s
	}
	return strings.Join(lines[len(lines)-n:], "\n")
}
