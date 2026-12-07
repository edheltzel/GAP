//go:build !unix

package find

import (
	"fmt"
	"io"
	"os"
)

func openRegular(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	return io.ReadAll(f)
}

func openMissing(err error) bool {
	return os.IsNotExist(err)
}
