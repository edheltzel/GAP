package main

import (
	"context"
	"errors"
	"io"
	"os"
)

type gapRenderKey struct{}
type gapRenderBudget struct {
	ctx     context.Context
	bytes   int64
	entries int
}

func gapRenderContext(ctx context.Context) context.Context {
	if ctx.Value(gapRenderKey{}) != nil {
		return ctx
	}
	b := &gapRenderBudget{ctx: ctx, bytes: 32 << 20, entries: 20000}
	return context.WithValue(ctx, gapRenderKey{}, b)
}
func (b *gapRenderBudget) entry() error {
	if b == nil {
		return nil
	}
	if e := b.ctx.Err(); e != nil {
		return e
	}
	b.entries--
	if b.entries < 0 {
		return errors.New("render entry limit exceeded")
	}
	return nil
}
func (b *gapRenderBudget) read(path string) ([]byte, error) {
	if b == nil {
		return os.ReadFile(path)
	}
	if e := b.ctx.Err(); e != nil {
		return nil, e
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	s, e := f.Stat()
	if e != nil || !s.Mode().IsRegular() || s.Size() > b.bytes {
		return nil, errors.New("render byte limit exceeded")
	}
	v, e := io.ReadAll(io.LimitReader(f, s.Size()+1))
	if e != nil || int64(len(v)) != s.Size() {
		return nil, errors.New("render source changed")
	}
	b.bytes -= int64(len(v))
	return v, b.ctx.Err()
}
