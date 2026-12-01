package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

func gapKnownParent(base, path string) error {
	rel, e := gapRelative(base, path)
	if e != nil {
		return e
	}
	r, e := os.OpenRoot(base)
	if e != nil {
		return e
	}
	defer r.Close()
	_, e = gapSubdirs(r, filepath.Dir(rel), false)
	return e
}

func gapLocalBytes(base, path string) ([]byte, error) {
	rel, err := gapRelative(base, path)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if _, err := gapSubdirs(root, filepath.Dir(rel), false); err != nil {
		return nil, err
	}
	info, err := root.Lstat(rel)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 2<<20 {
		return nil, errors.New("nonregular or oversized input file")
	}
	f, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(actual, info) {
		return nil, errors.New("input changed while opening")
	}
	b, err := io.ReadAll(io.LimitReader(f, (2<<20)+1))
	if len(b) > 2<<20 {
		return nil, errors.New("oversized input file")
	}
	return b, err
}
