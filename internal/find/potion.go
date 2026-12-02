package find

import (
	"context"
	"fmt"
	"os"

	"github.com/trengrj/go-potion"
)

const ReasonNoModel = "run gap reindex to enable semantic search"

type potionEmbedder struct {
	model *potion.Potion
}

func OpenEmbedder(modelsDir string) (Embedder, string) {
	if !Verified(modelsDir) {
		return nil, ReasonNoModel
	}
	if err := os.Setenv("GO_POTION_HOME", modelsDir); err != nil {
		return nil, fmt.Sprintf("embedding model: %v", err)
	}
	model, err := potion.New(context.Background(), potion.BASE8M)
	if err != nil {
		return nil, fmt.Sprintf("embedding model: %v", err)
	}
	return potionEmbedder{model: model}, ""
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
