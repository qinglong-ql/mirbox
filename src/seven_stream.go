package main

// 7z/RAR 大文件的"边解压边读"：以前要等整个文件解压完才返回第一个字节，
// 现在起一个后台解压任务，边写缓存边放行读取。内存占用与文件大小无关。

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
)

type sevenJob struct {
	mu    sync.Mutex
	cond  *sync.Cond
	path  string
	mat   int64
	done  bool
	err   error
	file  *os.File // 读取句柄（ReadAt 可并发）
	cmd   *exec.Cmd
	start bool
}

func newSevenJob(path string) *sevenJob {
	j := &sevenJob{path: path}
	j.cond = sync.NewCond(&j.mu)
	return j
}

// readSeven：等待 [off, off+len) 的解压数据就绪后读取。
func (a *Archive) readSeven(n *Node, buf []byte, off int64) (int, error) {
	j, err := a.streamFile(n)
	if err != nil {
		return 0, err
	}
	need := off + int64(len(buf))
	if need > n.Size {
		need = n.Size
	}
	j.mu.Lock()
	for j.mat < need && !j.done {
		j.cond.Wait()
	}
	mat, done, jerr := j.mat, j.done, j.err
	j.mu.Unlock()

	if off >= mat {
		if jerr != nil {
			return 0, jerr
		}
		if done {
			return 0, nil
		}
	}
	if j.file == nil {
		f, err := os.Open(j.path)
		if err != nil {
			return 0, err
		}
		j.mu.Lock()
		if j.file == nil {
			j.file = f
		} else {
			f.Close()
		}
		j.mu.Unlock()
	}
	want := len(buf)
	if off+int64(want) > mat {
		want = int(mat - off)
	}
	if want <= 0 {
		return 0, nil
	}
	m, rerr := j.file.ReadAt(buf[:want], off)
	if rerr != nil && m > 0 {
		rerr = nil
	}
	return m, rerr
}

// streamFile：取得（或新建）某个条目的解压任务，后台跑 7z 并把输出写进缓存文件。
func (a *Archive) streamFile(n *Node) (*sevenJob, error) {
	a.mu.Lock()
	if a.jobs == nil {
		a.jobs = map[string]*sevenJob{}
	}
	if j := a.jobs[n.Raw]; j != nil {
		a.mu.Unlock()
		return j, nil
	}
	path := fmt.Sprintf("%s/stream-%d", strings.TrimRight(a.ensureCacheDir(), `\/`), len(a.jobs))
	j := newSevenJob(path)
	a.jobs[n.Raw] = j
	a.mu.Unlock()

	go a.runSevenJob(n, j)
	return j, nil
}

func (a *Archive) runSevenJob(n *Node, j *sevenJob) {
	fail := func(e error) {
		j.mu.Lock()
		j.err = e
		j.done = true
		j.cond.Broadcast()
		j.mu.Unlock()
	}
	sz := a.seven
	if sz == "" {
		fail(fmt.Errorf("缺少 7z.exe"))
		return
	}
	var last string
	for _, cand := range []string{n.Raw, strings.ReplaceAll(n.Raw, "\\", "/"), strings.ReplaceAll(n.Raw, "/", "\\")} {
		xargs := []string{"x", "-so", "-y", "-sccUTF-8", "-bd"}
		if a.Password != "" {
			xargs = append(xargs, "-p"+a.Password)
		}
		xargs = append(xargs, a.Path, cand)
		cmd := exec.Command(sz, xargs...)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		var errTail tailBuf
		errTail.max = 4096
		cmd.Stderr = &errTail
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			fail(err)
			return
		}
		if err := cmd.Start(); err != nil {
			fail(err)
			return
		}
		j.mu.Lock()
		j.cmd = cmd
		j.mu.Unlock()
		out, err := os.Create(j.path)
		if err != nil {
			cmd.Wait()
			fail(err)
			return
		}
		buf := make([]byte, 1<<20)
		for {
			m, rerr := stdout.Read(buf)
			if m > 0 {
				if _, werr := out.Write(buf[:m]); werr != nil {
					cmd.Wait()
					out.Close()
					fail(werr)
					return
				}
				j.mu.Lock()
				j.mat += int64(m)
				cacheGrow(j.path, int64(m))
				j.cond.Broadcast()
				j.mu.Unlock()
			}
			if rerr != nil {
				break
			}
		}
		runErr := cmd.Wait()
		out.Close()
		j.mu.Lock()
		j.cmd = nil
		j.mu.Unlock()
		if runErr == nil {
			j.mu.Lock()
			j.done = true
			j.err = nil
			j.cond.Broadcast()
			j.mu.Unlock()
			return
		}
		last = strings.TrimSpace(errTail.String())
		os.Remove(j.path)
		j.mu.Lock()
		j.mat = 0
		j.cond.Broadcast()
		j.mu.Unlock()
	}
	fail(fmt.Errorf("7-Zip 提取失败: %s", last))
}

func (a *Archive) closeSevenJobs() {
	a.mu.Lock()
	jobs := make([]*sevenJob, 0, len(a.jobs))
	for _, j := range a.jobs {
		jobs = append(jobs, j)
	}
	a.mu.Unlock()
	for _, j := range jobs {
		j.mu.Lock()
		if j.cmd != nil && j.cmd.Process != nil {
			j.cmd.Process.Kill()
		}
		if j.file != nil {
			j.file.Close()
			j.file = nil
		}
		j.mu.Unlock()
	}
}
