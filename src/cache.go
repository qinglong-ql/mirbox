package main

// 磁盘缓存管理：挂载时的解压产物全部落在 %LOCALAPPDATA%\Mirbox\cache，
// 总量有硬上限（默认 512MB，MIRBOX_CACHE_MB 可调），超了按最久未用淘汰；
// 进程被强杀留下的目录在下次启动时清掉。

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type cacheMeta struct {
	size   int64
	usedAt time.Time
	pins   int
}

type cacheState struct {
	mu    sync.Mutex
	root  string
	limit int64
	used  int64
	files map[string]*cacheMeta
	ready bool
}

var diskCache = &cacheState{files: map[string]*cacheMeta{}}

// cacheInit：初始化缓存根目录、读取上限、清理已退出进程的残留。
func cacheInit() {
	diskCache.mu.Lock()
	if diskCache.ready {
		diskCache.mu.Unlock()
		return
	}
	diskCache.root = filepath.Join(dataDir(), "cache")
	os.MkdirAll(diskCache.root, 0755)
	diskCache.limit = 512 << 20
	if s := os.Getenv("MIRBOX_CACHE_MB"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n >= 64 {
			diskCache.limit = int64(n) << 20
		}
	}
	diskCache.ready = true
	diskCache.mu.Unlock()
	cleanStaleCache()
}

// cleanStaleCache：缓存目录名都以 "-<pid>" 结尾，进程不在了就整目录删除。
func cleanStaleCache() {
	ents, err := os.ReadDir(diskCache.root)
	if err != nil {
		return
	}
	self := os.Getpid()
	removed := 0
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		i := strings.LastIndex(name, "-")
		if i < 0 {
			continue
		}
		pid, err := strconv.Atoi(name[i+1:])
		if err != nil || pid == self {
			continue
		}
		if !pidAlive(pid) {
			os.RemoveAll(filepath.Join(diskCache.root, name))
			removed++
		}
	}
	if removed > 0 {
		logf("cache: 清理了 %d 个残留目录", removed)
	}
}

// cacheTouch：登记/更新一个缓存文件，并触发超限淘汰。
func cacheTouch(path string, size int64) {
	diskCache.mu.Lock()
	defer diskCache.mu.Unlock()
	m := diskCache.files[path]
	if m == nil {
		m = &cacheMeta{size: size}
		diskCache.files[path] = m
		diskCache.used += size
	} else if size > m.size {
		diskCache.used += size - m.size
		m.size = size
	}
	m.usedAt = time.Now()
	diskCache.evictLocked(path)
}

// cacheGrow：文件增长时补记增量（ZIP 前缀缓存边解压边写）。
func cacheGrow(path string, delta int64) {
	if delta <= 0 {
		return
	}
	diskCache.mu.Lock()
	m := diskCache.files[path]
	if m == nil {
		m = &cacheMeta{}
		diskCache.files[path] = m
	}
	m.size += delta
	diskCache.used += delta
	m.usedAt = time.Now()
	diskCache.evictLocked(path)
	diskCache.mu.Unlock()
}

func cachePin(path string) {
	diskCache.mu.Lock()
	if m := diskCache.files[path]; m != nil {
		m.pins++
	}
	diskCache.mu.Unlock()
}

func cacheUnpin(path string) {
	diskCache.mu.Lock()
	if m := diskCache.files[path]; m != nil && m.pins > 0 {
		m.pins--
	}
	diskCache.mu.Unlock()
}

// cacheForgetDir：卸载时把该目录下的登记项移除（文件由 RemoveAll 统一删）。
func cacheForgetDir(dir string) {
	diskCache.mu.Lock()
	defer diskCache.mu.Unlock()
	for p, m := range diskCache.files {
		if strings.HasPrefix(p, dir) {
			diskCache.used -= m.size
			delete(diskCache.files, p)
		}
	}
}

// evictLocked：超过上限时按最久未用淘汰；keep 与正在读的（pins>0）不动。
func (c *cacheState) evictLocked(keep string) {
	if c.used <= c.limit {
		return
	}
	type item struct {
		p string
		m *cacheMeta
	}
	var items []item
	for p, m := range c.files {
		if p == keep || m.pins > 0 {
			continue
		}
		items = append(items, item{p, m})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].m.usedAt.Before(items[j].m.usedAt) })
	for _, it := range items {
		if c.used <= c.limit {
			break
		}
		os.Remove(it.p)
		c.used -= it.m.size
		delete(c.files, it.p)
	}
}

// cacheStat：文件还在不在（可能被淘汰），在就顺手 touch。
func cacheStat(path string) (int64, bool) {
	fi, err := os.Stat(path)
	if err != nil {
		diskCache.mu.Lock()
		if m := diskCache.files[path]; m != nil {
			diskCache.used -= m.size
			delete(diskCache.files, path)
		}
		diskCache.mu.Unlock()
		return 0, false
	}
	cacheTouch(path, fi.Size())
	return fi.Size(), true
}
