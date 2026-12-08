package main

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"io"
	"sync/atomic"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
)

type confirmFrame struct {
	epoch             uint64
	top, shown, total int
}

type confirmOutput struct {
	term.File
	marker string
	last   atomic.Pointer[confirmFrame]
}

func newConfirmOutput(file term.File) *confirmOutput {
	return &confirmOutput{File: file, marker: "gap/" + rand.Text() + "/"}
}

func (o *confirmOutput) title(f confirmFrame) string {
	return fmt.Sprintf("%s%d/%d/%d/%d", o.marker, f.epoch, f.top, f.shown, f.total)
}

func (o *confirmOutput) Write(p []byte) (int, error) {
	prefix := []byte("\x1b]2;" + o.marker)
	start := bytes.Index(p, prefix)
	if start < 0 {
		return o.File.Write(p)
	}
	startOfFrame := start + len(prefix)
	end := bytes.IndexByte(p[startOfFrame:], '\a')
	if end < 0 {
		return 0, io.ErrShortWrite
	}
	var f confirmFrame
	if _, err := fmt.Sscanf(string(p[startOfFrame:startOfFrame+end]), "%d/%d/%d/%d", &f.epoch, &f.top, &f.shown, &f.total); err != nil {
		return 0, err
	}
	output := bytes.Replace(p, p[start:startOfFrame+end+1], []byte(ansi.SetWindowTitle("gap")), 1)
	if n, err := o.File.Write(output); err != nil {
		return 0, err
	} else if n != len(output) {
		return 0, io.ErrShortWrite
	}
	o.last.Store(&f)
	return len(p), nil
}

func (m *tuiModel) observeConfirmFrame() {
	f := &m.confirmFrame
	if m.confirmOut != nil {
		f = m.confirmOut.last.Load()
	}
	if f == nil || f.epoch != m.confirmEpoch {
		return
	}
	m.confirmShown = f.shown
	if f.shown == 0 {
		return
	}
	if len(m.confirmSeen) != f.total {
		m.confirmSeen = make([]bool, f.total)
	}
	for i := f.top; i < f.top+f.shown; i++ {
		m.confirmSeen[i] = true
	}
}
