package main

import "bytes"

type gapBoundedOutput struct {
	buf       bytes.Buffer
	Limit     int
	Truncated bool
}

func (b *gapBoundedOutput) Write(p []byte) (int, error) {
	left := max(0, b.Limit-b.buf.Len())
	if len(p) > left {
		b.Truncated = true
	}
	_, err := b.buf.Write(p[:min(len(p), left)])
	return len(p), err
}
