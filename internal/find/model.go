package find

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const (
	ModelName     = "BASE8M"
	ModelRevision = "bf8b056651a2c21b8d2565580b8569da283cab23"
	ModelBaseURL  = "https://huggingface.co/minishlab/potion-base-8M/resolve/" + ModelRevision
	markerName    = "verified"
	safetensors   = "model.safetensors"
	tokenizer     = "tokenizer.json"
)

type modelFile struct {
	Name   string
	Size   int64
	SHA256 string
}

var modelFiles = []modelFile{
	{Name: safetensors, Size: 30236760, SHA256: "f65d0f325faadc1e121c319e2faa41170d3fa07d8c89abd48ca5358d9a223de2"},
	{Name: tokenizer, Size: 683666, SHA256: "e67e803f624fb4d67dea1c730d06e1067e1b14d830e2c2202569e3ef0f70bb50"},
}

type marker struct {
	Revision          string `json:"revision"`
	SafetensorsSHA256 string `json:"safetensors_sha256"`
	TokenizerSHA256   string `json:"tokenizer_sha256"`
}

func ModelDir(modelsDir string) string {
	return filepath.Join(modelsDir, ModelName)
}

func Fetch(ctx context.Context, client *http.Client, baseURL, modelsDir string) error {
	if client == nil {
		client = http.DefaultClient
	}
	dir := ModelDir(modelsDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(dir, markerName)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	temps := make([]string, 0, len(modelFiles))
	defer func() {
		for _, t := range temps {
			os.Remove(t)
		}
	}()
	m := marker{Revision: ModelRevision}
	for _, f := range modelFiles {
		tmp, err := download(ctx, client, strings.TrimSuffix(baseURL, "/")+"/"+f.Name, dir, f)
		if tmp != "" {
			temps = append(temps, tmp)
		}
		if err != nil {
			return err
		}
		switch f.Name {
		case safetensors:
			m.SafetensorsSHA256 = f.SHA256
		case tokenizer:
			m.TokenizerSHA256 = f.SHA256
		}
	}
	for i, f := range modelFiles {
		if err := os.Rename(temps[i], filepath.Join(dir, f.Name)); err != nil {
			return err
		}
	}
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, markerName), 0o644, func(w io.Writer) error {
		_, err := w.Write(append(data, '\n'))
		return err
	})
}

func download(ctx context.Context, client *http.Client, url, dir string, want modelFile) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("download %s: %w", want.Name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download %s: %s", want.Name, resp.Status)
	}
	f, err := os.CreateTemp(dir, "."+want.Name+".tmp-*")
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, want.Size+1))
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, 0o644)
	}
	if err != nil {
		return tmp, fmt.Errorf("download %s: %w", want.Name, err)
	}
	if n != want.Size {
		return tmp, fmt.Errorf("download %s: got %d bytes, want %d", want.Name, n, want.Size)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want.SHA256 {
		return tmp, fmt.Errorf("download %s: sha256 %s, want %s", want.Name, got, want.SHA256)
	}
	return tmp, nil
}

func Verified(modelsDir string) bool {
	dir := ModelDir(modelsDir)
	for _, f := range modelFiles {
		info, err := os.Stat(filepath.Join(dir, f.Name))
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, markerName))
	if err != nil {
		return false
	}
	var m marker
	if err := json.Unmarshal(data, &m); err != nil {
		return false
	}
	return m.Revision == ModelRevision
}
