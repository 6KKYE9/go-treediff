package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type FileInfo struct {
	Rel  string
	Size int64
	Hash string // 只有需要时才算，不然大目录会很慢
}

type Kind int

const (
	OnlyLeft Kind = iota
	OnlyRight
	Differ
	Same
)

func (k Kind) String() string {
	switch k {
	case OnlyLeft:
		return "只在左边"
	case OnlyRight:
		return "只在右边"
	case Differ:
		return "内容不同"
	}
	return "相同"
}

type Change struct {
	Rel                 string
	Kind                Kind
	LeftSize, RightSize int64
	Reason              string // 内容不同时说明是大小不同还是哈希不同
}

type Options struct {
	ByHash  bool     // 大小相同时再比哈希，慢但准
	Ignore  []string // 忽略的路径片段
	MaxSize int64    // 超过这个大小就不比哈希了，0 表示不限
}

var ErrNotDir = errors.New("不是一个目录")

func Scan(root string, opt Options) (map[string]FileInfo, error) {
	st, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, ErrNotDir
	}

	out := map[string]FileInfo{}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			// 单个文件读不了就跳过，不要让整次扫描失败
			return nil
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}

		if shouldIgnore(rel, opt.Ignore) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}

		info, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		out[rel] = FileInfo{Rel: rel, Size: info.Size()}
		return nil
	})
	return out, err
}

func shouldIgnore(rel string, pats []string) bool {
	for _, p := range pats {
		if p == "" {
			continue
		}
		// 按路径段匹配，避免 "src" 误伤 "mysrcfile.go"
		for _, seg := range strings.Split(rel, "/") {
			if seg == p {
				return true
			}
		}
		if strings.Contains(rel, p) && strings.ContainsAny(p, "/.") {
			return true
		}
	}
	return false
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	// 流式读，别一次性读进内存，大文件会爆
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func Diff(leftRoot, rightRoot string, opt Options) ([]Change, error) {
	left, err := Scan(leftRoot, opt)
	if err != nil {
		return nil, err
	}
	right, err := Scan(rightRoot, opt)
	if err != nil {
		return nil, err
	}

	// 两边的所有路径合到一起，去重后排序，输出才稳定
	seen := map[string]bool{}
	for k := range left {
		seen[k] = true
	}
	for k := range right {
		seen[k] = true
	}
	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var out []Change
	for _, k := range keys {
		l, inL := left[k]
		r, inR := right[k]

		switch {
		case inL && !inR:
			out = append(out, Change{Rel: k, Kind: OnlyLeft, LeftSize: l.Size})
		case !inL && inR:
			out = append(out, Change{Rel: k, Kind: OnlyRight, RightSize: r.Size})
		default:
			c := Change{Rel: k, LeftSize: l.Size, RightSize: r.Size}
			if l.Size != r.Size {
				c.Kind = Differ
				c.Reason = "大小不同"
				out = append(out, c)
				continue
			}
			if !opt.ByHash {
				c.Kind = Same
				out = append(out, c)
				continue
			}
			// 大小一样，比哈希才能确定内容是否真的一样
			if opt.MaxSize > 0 && l.Size > opt.MaxSize {
				c.Kind = Same
				c.Reason = "文件太大，只比了大小"
				out = append(out, c)
				continue
			}
			lh, lerr := hashFile(filepath.Join(leftRoot, filepath.FromSlash(k)))
			rh, rerr := hashFile(filepath.Join(rightRoot, filepath.FromSlash(k)))
			if lerr != nil || rerr != nil {
				c.Kind = Differ
				c.Reason = "读不了，没法比"
				out = append(out, c)
				continue
			}
			if lh != rh {
				c.Kind = Differ
				c.Reason = "内容不同"
			} else {
				c.Kind = Same
			}
			out = append(out, c)
		}
	}
	return out, nil
}

type Summary struct {
	OnlyLeft, OnlyRight, Differ, Same int
}

func Summarize(cs []Change) Summary {
	var s Summary
	for _, c := range cs {
		switch c.Kind {
		case OnlyLeft:
			s.OnlyLeft++
		case OnlyRight:
			s.OnlyRight++
		case Differ:
			s.Differ++
		case Same:
			s.Same++
		}
	}
	return s
}

func (s Summary) Identical() bool {
	return s.OnlyLeft == 0 && s.OnlyRight == 0 && s.Differ == 0
}
