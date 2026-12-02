package main

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
)

type commandProbe struct {
	parent, dir *os.Root
	name        string
	files       map[string]os.FileInfo
	keys        map[string]string
}

func openCommandProbe(home, dir string) *commandProbe {
	root, err := os.OpenRoot(home)
	if err != nil {
		return nil
	}
	defer root.Close()
	if _, err := gapSubdirs(root, dir, false); err != nil {
		return nil
	}
	for ; ; dir = filepath.Dir(dir) {
		parent, err := root.OpenRoot(dir)
		if err != nil {
			if !os.IsNotExist(err) || dir == "." {
				return nil
			}
			continue
		}
		name := ".gap-command-" + rand.Text()
		if err := parent.Mkdir(name, 0700); err != nil {
			parent.Close()
			return nil
		}
		probe, err := parent.OpenRoot(name)
		if err != nil {
			parent.Remove(name)
			parent.Close()
			return nil
		}
		return &commandProbe{parent, probe, name, map[string]os.FileInfo{}, map[string]string{}}
	}
}

func (p *commandProbe) key(name string) string {
	if p == nil || !filepath.IsLocal(name) || name == "." || name != filepath.Base(name) {
		return name
	}
	if key, ok := p.keys[name]; ok {
		return key
	}
	key := name
	f, err := p.dir.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		info, err := f.Stat()
		f.Close()
		if err == nil {
			p.files[name] = info
		} else {
			p.dir.Remove(name)
		}
	} else if os.IsExist(err) {
		if info, err := p.dir.Lstat(name); err == nil {
			for spelling, original := range p.files {
				if os.SameFile(info, original) {
					key = spelling
					break
				}
			}
		}
	}
	p.keys[name] = key
	return key
}

func (p *commandProbe) close() error {
	if p == nil {
		return nil
	}
	defer p.parent.Close()
	for name, original := range p.files {
		if info, err := p.dir.Lstat(name); err == nil && os.SameFile(info, original) {
			p.dir.Remove(name)
		}
	}
	original, err := p.dir.Stat(".")
	p.dir.Close()
	if err != nil {
		return err
	}
	info, err := p.parent.Lstat(p.name)
	if err != nil {
		return err
	}
	if !os.SameFile(info, original) {
		return errors.New("command probe directory changed before cleanup")
	}
	return p.parent.Remove(p.name)
}
