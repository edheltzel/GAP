package find

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"unsafe"

	"github.com/trengrj/go-potion"
)

const (
	ReasonNoModel       = "run gap reindex to enable semantic search"
	potionModuleVersion = "v0.2.0"
)

type potionEmbedder struct {
	model *potion.Potion
}

func OpenEmbedder(modelsDir string) (Embedder, string) {
	return openEmbedder(modelsDir, false)
}

func OpenEmbedderReadOnly(modelsDir string) (Embedder, string) {
	return openEmbedder(modelsDir, true)
}

func openEmbedder(modelsDir string, readOnly bool) (Embedder, string) {
	if !Verified(modelsDir) {
		return nil, ReasonNoModel
	}
	if !readOnly {
		return loadEmbedder(modelsDir, false)
	}
	emb, reason, err := copyAndLoad(modelsDir)
	if err != nil {
		return nil, fmt.Sprintf("embedding model: %v", err)
	}
	return emb, reason
}

func copyAndLoad(modelsDir string) (emb Embedder, reason string, err error) {
	src := ModelDir(modelsDir)
	parent, err := modelScratchParent()
	if err != nil {
		return nil, "", err
	}
	dir, err := os.MkdirTemp(parent, "gap-model-")
	if err != nil {
		return nil, "", err
	}
	defer func() {
		if rmErr := os.RemoveAll(dir); rmErr != nil && !os.IsNotExist(rmErr) {
			fmt.Fprintf(os.Stderr, "gap: removing the model copy: %v\n", rmErr)
		}
	}()
	dst := filepath.Join(dir, ModelName)
	if err = os.Mkdir(dst, 0o755); err != nil {
		return nil, "", err
	}
	for _, name := range []string{safetensors, tokenizer, markerName} {
		if err = copyFile(filepath.Join(src, name), filepath.Join(dst, name)); err != nil {
			return nil, "", err
		}
	}
	emb, reason = loadEmbedder(dir, true)
	return emb, reason, nil
}

var loadEmbedderHook func()

func loadEmbedder(home string, readOnly bool) (Embedder, string) {
	if err := os.Setenv("GO_POTION_HOME", home); err != nil {
		return nil, fmt.Sprintf("embedding model: %v", err)
	}
	if loadEmbedderHook != nil {
		loadEmbedderHook()
	}
	model, err := potion.New(context.Background(), potion.BASE8M)
	if err != nil {
		return nil, fmt.Sprintf("embedding model: %v", err)
	}
	if readOnly {
		if err := detachModel(model); err != nil {
			return nil, fmt.Sprintf("embedding model: %v", err)
		}
	}
	return potionEmbedder{model: model}, ""
}

type potionOpened struct {
	embeddings []float32
	dimensions int
	weights    []float64
	mapping    []int64
	tok        any
	unmap      func() error
}

func potionLayout() bool {
	want := reflect.TypeOf(potionOpened{})
	got := reflect.TypeOf(potion.Potion{})
	if got.NumField() != want.NumField() || got.Size() != want.Size() || got.Align() != want.Align() {
		return false
	}
	for i := range got.NumField() {
		gf, wf := got.Field(i), want.Field(i)
		if gf.Offset != wf.Offset || gf.Type.Kind() != wf.Type.Kind() || gf.Type.Size() != wf.Type.Size() || gf.Type.Align() != wf.Type.Align() {
			return false
		}
	}
	return true
}

func detachModel(model *potion.Potion) error {
	if !potionLayout() {
		return fmt.Errorf("go-potion %s changed its model layout", potionModuleVersion)
	}
	opened := (*potionOpened)(unsafe.Pointer(model))
	owned := make([]float32, len(opened.embeddings))
	copy(owned, opened.embeddings)
	opened.embeddings = owned
	if opened.unmap != nil {
		unmap := opened.unmap
		opened.unmap = nil
		if err := unmap(); err != nil {
			return err
		}
	}
	return model.Close()
}

func modelScratchParent() (string, error) {
	tmp, err := resolvedPath(os.TempDir())
	if err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return tmp, nil
	}
	gap, err := resolvedPath(filepath.Join(home, ".gap"))
	if err != nil {
		return "", err
	}
	if !within(gap, tmp) {
		return tmp, nil
	}
	parent := filepath.Dir(gap)
	if parent == gap || within(gap, parent) {
		return "", fmt.Errorf("the temp dir %s is inside %s and has no sibling outside it", tmp, gap)
	}
	return parent, nil
}

func resolvedPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	rest := ""
	for {
		real, err := filepath.EvalSymlinks(abs)
		if err == nil {
			return filepath.Join(real, rest), nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			return filepath.Join(abs, rest), nil
		}
		rest = filepath.Join(filepath.Base(abs), rest)
		abs = parent
	}
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", filepath.Base(src))
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (potionEmbedder) Revision() string { return ModelRevision }

func (e potionEmbedder) Embed(texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, t := range texts {
		v, err := e.model.Encode(t)
		if err != nil {
			return nil, fmt.Errorf("text %d: %w", i, err)
		}
		out[i] = v
	}
	return out, nil
}
