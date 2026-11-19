package main

// 原生压缩写出：zip / tar / tar.gz 走 Go 标准库，不依赖完整版 7-Zip。

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
)

func eachEntry(ctx context.Context, base string, rels []string, fn func(full, name string, st os.FileInfo) error) error {
	for _, rel := range rels {
		if err := ctx.Err(); err != nil {
			return err
		}
		full := filepath.Join(base, rel)
		st, err := os.Stat(full)
		if err != nil {
			return err
		}
		if !st.IsDir() {
			if err := fn(full, filepath.ToSlash(rel), st); err != nil {
				return err
			}
			continue
		}
		err = filepath.WalkDir(full, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			r, err := filepath.Rel(base, p)
			if err != nil {
				return err
			}
			name := filepath.ToSlash(r)
			si, err := d.Info()
			if err != nil {
				return err
			}
			if d.IsDir() {
				name += "/"
			}
			return fn(p, name, si)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func copyCtx(ctx context.Context, dst io.Writer, src io.Reader, prog func(done, total int64), done *int64, total int64) error {
	buf := make([]byte, 1<<20)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, er := src.Read(buf)
		if n > 0 {
			if _, err := dst.Write(buf[:n]); err != nil {
				return err
			}
			*done += int64(n)
			if prog != nil {
				prog(*done, total)
			}
		}
		if er == io.EOF {
			return nil
		}
		if er != nil {
			return er
		}
	}
}

func writeZipNative(ctx context.Context, base string, rels []string, out string, prog func(done, total int64)) error {
	var total int64
	for _, r := range rels {
		total += pathSize(filepath.Join(base, r))
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	var done int64
	err = eachEntry(ctx, base, rels, func(full, name string, st os.FileInfo) error {
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: st.ModTime()}
		if st.IsDir() {
			hdr.Method = zip.Store
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		if st.IsDir() {
			return nil
		}
		src, err := os.Open(full)
		if err != nil {
			return err
		}
		defer src.Close()
		return copyCtx(ctx, w, src, prog, &done, total)
	})
	if err != nil {
		os.Remove(out)
		return err
	}
	if err := zw.Close(); err != nil {
		os.Remove(out)
		return err
	}
	return f.Close()
}

func writeTarNative(ctx context.Context, base string, rels []string, out, comp string, prog func(done, total int64)) error {
	var total int64
	for _, r := range rels {
		total += pathSize(filepath.Join(base, r))
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	var top io.WriteCloser = f
	if comp == "gz" {
		top = gzip.NewWriter(f)
	}
	tw := tar.NewWriter(top)
	var done int64
	err = eachEntry(ctx, base, rels, func(full, name string, st os.FileInfo) error {
		hdr, err := tar.FileInfoHeader(st, "")
		if err != nil {
			return err
		}
		hdr.Name = name
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if st.IsDir() {
			return nil
		}
		src, err := os.Open(full)
		if err != nil {
			return err
		}
		defer src.Close()
		return copyCtx(ctx, tw, src, prog, &done, total)
	})
	if err == nil {
		err = tw.Close()
	}
	if err == nil && comp == "gz" {
		err = top.Close()
	}
	if err == nil {
		err = f.Close()
	}
	if err != nil {
		os.Remove(out)
	}
	return err
}