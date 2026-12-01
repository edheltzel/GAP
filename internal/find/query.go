package find

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/richardwooding/bm25"
)

const rrfK = 60

const (
	VectorOn  = "on"
	VectorOff = "off"
)

type Embedder interface {
	Revision() string
	Embed(texts []string) ([][]float32, error)
}

type Hit struct {
	Chunk int
	Score float64
}

type Retriever interface {
	Name() string
	Rank(query string, qvec []float32, idx *Loaded) []Hit
}

type Result struct {
	Pkg, Skill, Path, Heading string
	RRF                       float64
	BM25Rank, VectorRank      *int
	Stale                     bool
}

type Response struct {
	Vector  string
	Reason  string
	Results []Result
}

type BM25 struct{}

func (BM25) Name() string { return "bm25" }

func (BM25) Rank(query string, _ []float32, idx *Loaded) []Hit {
	if idx == nil || len(idx.Chunks) == 0 {
		return nil
	}
	width := len(strconv.Itoa(len(idx.Chunks)))
	corpus := bm25.New()
	for i, c := range idx.Chunks {
		corpus.Add(fmt.Sprintf("%0*d", width, i), c.Doc())
	}
	var hits []Hit
	for _, r := range corpus.Search(query, 0) {
		if r.Score == 0 || math.IsNaN(r.Score) {
			continue
		}
		i, err := strconv.Atoi(r.ID)
		if err != nil {
			continue
		}
		hits = append(hits, Hit{Chunk: i, Score: r.Score})
	}
	return hits
}

type Vector struct{}

func (Vector) Name() string { return "vector" }

func (Vector) Rank(_ string, qvec []float32, idx *Loaded) []Hit {
	if idx == nil || len(qvec) == 0 {
		return nil
	}
	var hits []Hit
	for i, v := range idx.Vectors {
		if len(v) != len(qvec) {
			continue
		}
		var dot, norm float64
		for j, x := range v {
			dot += float64(x) * float64(qvec[j])
			norm += float64(x) * float64(x)
		}
		if norm == 0 {
			continue
		}
		score := dot / math.Sqrt(norm)
		if score == 0 || math.IsNaN(score) || math.IsInf(score, 0) {
			continue
		}
		hits = append(hits, Hit{Chunk: i, Score: score})
	}
	slices.SortStableFunc(hits, func(a, b Hit) int {
		if c := cmp.Compare(b.Score, a.Score); c != 0 {
			return c
		}
		return cmp.Compare(a.Chunk, b.Chunk)
	})
	return hits
}

func Normalize(v []float32) bool {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	norm := math.Sqrt(sum)
	if norm == 0 || math.IsNaN(norm) || math.IsInf(norm, 0) {
		return false
	}
	for i := range v {
		v[i] = float32(float64(v[i]) / norm)
	}
	return true
}

func Search(idx *Loaded, emb Embedder, q string, k int) Response {
	resp := Response{Vector: VectorOff}
	if idx == nil {
		resp.Reason = "no search index"
		return resp
	}
	qvec, reason := queryVector(idx, emb, q)
	resp.Reason = reason
	lists := [][]Hit{BM25{}.Rank(q, nil, idx)}
	if qvec != nil {
		resp.Vector = VectorOn
		lists = append(lists, Vector{}.Rank(q, qvec, idx))
	}
	resp.Results = fuse(idx, lists, k)
	return resp
}

func queryVector(idx *Loaded, emb Embedder, q string) ([]float32, string) {
	if emb == nil {
		return nil, ReasonNoModel
	}
	rev := emb.Revision()
	for _, r := range idx.Revisions {
		if r != rev {
			return nil, "some indexed packages have no vectors for the current model; run gap reindex"
		}
	}
	vecs, err := emb.Embed([]string{q})
	if err != nil {
		return nil, fmt.Sprintf("embed query: %v", err)
	}
	if len(vecs) != 1 || len(vecs[0]) == 0 {
		return nil, "embed query: no vector"
	}
	qvec := slices.Clone(vecs[0])
	if !Normalize(qvec) {
		return nil, "the query has no words the embedding model knows"
	}
	return qvec, ""
}

type skillKey struct{ pkg, skill string }

type fused struct {
	chunk, best int
	ranks       [2]*int
	rrf         float64
}

func fuse(idx *Loaded, lists [][]Hit, k int) []Result {
	acc := map[skillKey]*fused{}
	for li, hits := range lists {
		rank := 0
		seen := map[skillKey]bool{}
		for _, h := range hits {
			if h.Chunk < 0 || h.Chunk >= len(idx.Chunks) {
				continue
			}
			c := idx.Chunks[h.Chunk]
			key := skillKey{c.Pkg, c.Skill}
			if seen[key] {
				continue
			}
			seen[key] = true
			rank++
			f := acc[key]
			if f == nil {
				f = &fused{chunk: h.Chunk, best: rank}
				acc[key] = f
			} else if rank < f.best {
				f.chunk, f.best = h.Chunk, rank
			}
			if li < len(f.ranks) {
				r := rank
				f.ranks[li] = &r
			}
			f.rrf += 1.0 / float64(rrfK+rank)
		}
	}
	out := make([]Result, 0, len(acc))
	for _, f := range acc {
		c := idx.Chunks[f.chunk]
		out = append(out, Result{
			Pkg: c.Pkg, Skill: c.Skill, Path: c.Path, Heading: c.Heading,
			RRF: f.rrf, BM25Rank: f.ranks[0], VectorRank: f.ranks[1], Stale: c.Stale,
		})
	}
	slices.SortFunc(out, func(a, b Result) int {
		if c := cmp.Compare(b.RRF, a.RRF); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Pkg, b.Pkg); c != 0 {
			return c
		}
		return cmp.Compare(a.Skill, b.Skill)
	})
	if k > 0 && k < len(out) {
		out = out[:k]
	}
	return out
}
