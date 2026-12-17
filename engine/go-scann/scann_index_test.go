package go_scann

import (
	"context"
	"math"
	"testing"
	vqlerrors "vqlite/errors"
)

func testVector(seed, dim int) []float32 {
	vec := make([]float32, dim)
	var norm float64
	for i := range vec {
		value := math.Sin(float64((seed+1)*(i+3))) + math.Cos(float64((seed+7)*(i+1)))
		vec[i] = float32(value)
		norm += value * value
	}
	norm = math.Sqrt(norm)
	for i := range vec {
		vec[i] /= float32(norm)
	}
	return vec
}

func testVectors(count, dim int) [][]float32 {
	vectors := make([][]float32, count)
	for i := range vectors {
		vectors[i] = testVector(i, dim)
	}
	return vectors
}

func testVIDs(count int, offset int64) []int64 {
	vids := make([]int64, count)
	for i := range vids {
		vids[i] = offset + int64(i)
	}
	return vids
}

func assertScaNNErrorKind(t *testing.T, err error, want vqlerrors.Kind) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected %s error, got nil", want)
	}
	if got := vqlerrors.KindOf(err); got != want {
		t.Fatalf("KindOf(%v) = %q, want %q", err, got, want)
	}
}

func TestScaNNIndexAddTrainSearchDumpAndReload(t *testing.T) {
	const (
		dim       = 16
		count     = 256
		indexID   = 17
		vidOffset = 10_000
	)

	index, err := NewScaNNIndex(t.TempDir(), dim, indexID)
	if err != nil {
		t.Fatalf("NewScaNNIndex() error = %v", err)
	}
	defer index.Destroy()

	vectors := testVectors(count, dim)
	vids := testVIDs(count, vidOffset)
	if err := index.AddWithIDs(vectors, vids); err != nil {
		t.Fatalf("AddWithIDs() error = %v", err)
	}

	stats := index.Statistics()
	if stats.DatasetSize != count {
		t.Fatalf("DatasetSize = %d, want %d", stats.DatasetSize, count)
	}
	if stats.VidSize != count {
		t.Fatalf("VidSize = %d, want %d", stats.VidSize, count)
	}
	if stats.VecDim != dim {
		t.Fatalf("VecDim = %d, want %d", stats.VecDim, dim)
	}

	if err := index.Train(0); err != nil {
		t.Fatalf("Train() error = %v", err)
	}
	stats = index.Statistics()
	if stats.IndexSize == 0 {
		t.Fatalf("IndexSize = 0 after Train()")
	}

	const target = 42
	results, err := index.Search(context.Background(), vectors[target], 5, 32, 32)
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(results) != 1 || len(results[0]) == 0 {
		t.Fatalf("expected search results, got %#v", results)
	}
	if got, want := results[0][0].Vid, vids[target]; got != want {
		t.Fatalf("top result vid = %d, want %d", got, want)
	}
	if got := results[0][0].From; got != indexID {
		t.Fatalf("result From = %d, want %d", got, indexID)
	}

	if err := index.Dump(); err != nil {
		t.Fatalf("Dump() error = %v", err)
	}
	reloadDir := index.IndexWorkDir
	index.Destroy()

	reloaded, err := NewScaNNIndex(reloadDir, dim, indexID)
	if err != nil {
		t.Fatalf("reload NewScaNNIndex() error = %v", err)
	}
	defer reloaded.Destroy()

	reloadedResults, err := reloaded.Search(context.Background(), vectors[target], 5, 32, 32)
	if err != nil {
		t.Fatalf("reloaded Search() error = %v", err)
	}
	if len(reloadedResults) != 1 || len(reloadedResults[0]) == 0 {
		t.Fatalf("expected reloaded search results, got %#v", reloadedResults)
	}
	if got, want := reloadedResults[0][0].Vid, vids[target]; got != want {
		t.Fatalf("reloaded top result vid = %d, want %d", got, want)
	}
}

func TestScaNNIndexValidationErrors(t *testing.T) {
	index, err := NewScaNNIndex(t.TempDir(), 4, 1)
	if err != nil {
		t.Fatalf("NewScaNNIndex() error = %v", err)
	}
	defer index.Destroy()

	err = index.AddWithIDs([][]float32{{1, 2, 3}}, []int64{1})
	assertScaNNErrorKind(t, err, vqlerrors.InvalidArgument)

	_, err = index.Search(context.Background(), []float32{1, 2, 3}, 1, 1, 1)
	assertScaNNErrorKind(t, err, vqlerrors.InvalidArgument)

	_, err = index.Search(context.Background(), []float32{1, 2, 3, 4}, 0, 1, 1)
	assertScaNNErrorKind(t, err, vqlerrors.InvalidArgument)

	_, err = index.Search(context.Background(), []float32{1, 2, 3, 4}, 1, 1, 1, 99)
	assertScaNNErrorKind(t, err, vqlerrors.InvalidArgument)

	_, err = index.Search(context.Background(), []float32{1, 2, 3, 4}, 1, 1, 1, -2)
	assertScaNNErrorKind(t, err, vqlerrors.InvalidArgument)
}

func TestScaNNIndexRerankModesAndTemporalDocDedup(t *testing.T) {
	const (
		dim     = 32
		numDocs = 24
		slices  = 6
		indexID = 5
	)

	index, err := NewScaNNIndex(t.TempDir(), dim, indexID)
	if err != nil {
		t.Fatalf("NewScaNNIndex() error = %v", err)
	}
	defer index.Destroy()

	phrase := testVector(777, dim)
	var vectors [][]float32
	var vids []int64
	for docID := int64(0); docID < numDocs; docID++ {
		base := testVector(int(docID)+10, dim)
		for s := int64(0); s < slices; s++ {
			vec := make([]float32, dim)
			var norm float64
			for d := 0; d < dim; d++ {
				var v float64
				if docID == 1 {
					// Doc 1 has 6 highly-matching slices (adjacent + repeated chorus)
					v = 0.96*float64(phrase[d]) + 0.04*float64(base[d]) + 0.01*float64(s+1)*math.Sin(float64(d+1))
				} else {
					v = 0.25*float64(phrase[d]) + 0.95*float64(testVector(int(docID*10+s), dim)[d])
				}
				vec[d] = float32(v)
				norm += v * v
			}
			norm = math.Sqrt(norm)
			for d := 0; d < dim; d++ {
				vec[d] /= float32(norm)
			}
			vectors = append(vectors, vec)
			vids = append(vids, (docID<<32)|(s*5))
		}
	}

	if err := index.AddWithIDs(vectors, vids); err != nil {
		t.Fatalf("AddWithIDs() error = %v", err)
	}
	if err := index.Train(0); err != nil {
		t.Fatalf("Train() error = %v", err)
	}

	for _, mode := range []int{RerankModeDefault, RerankModeOff, RerankModeSingle, RerankModeFull} {
		res, err := index.Search(context.Background(), phrase, 10, 32, 64, mode)
		if err != nil {
			t.Fatalf("Search(mode=%d) error = %v", mode, err)
		}
		if len(res) != 1 || len(res[0]) != 10 {
			t.Fatalf("Search(mode=%d) len = %d, want 10", mode, len(res[0]))
		}
		seenDocs := make(map[int64]bool)
		for rank, item := range res[0] {
			if item.Score <= 0 {
				t.Fatalf("Search(mode=%d) rank=%d non-positive score=%f", mode, rank, item.Score)
			}
			if rank > 0 && item.Score >= res[0][rank-1].Score {
				t.Fatalf("Search(mode=%d) scores not descending at rank=%d: %f >= %f", mode, rank, item.Score, res[0][rank-1].Score)
			}
			docID := item.Vid >> 32
			if seenDocs[docID] {
				t.Fatalf("Search(mode=%d) duplicate docID=%d in single-query top-10", mode, docID)
			}
			seenDocs[docID] = true
		}
		if gotTopDoc := res[0][0].Vid >> 32; gotTopDoc != 1 {
			t.Fatalf("Search(mode=%d) top docID = %d, want 1", mode, gotTopDoc)
		}
	}
}

func TestScaNNIndexSearchHonorsCanceledContext(t *testing.T) {
	index, err := NewScaNNIndex(t.TempDir(), 4, 1)
	if err != nil {
		t.Fatalf("NewScaNNIndex() error = %v", err)
	}
	defer index.Destroy()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = index.Search(ctx, []float32{1, 0, 0, 0}, 1, 1, 1)
	assertScaNNErrorKind(t, err, vqlerrors.Unavailable)
}

func TestScaNNIndexStatisticsAfterDestroy(t *testing.T) {
	index, err := NewScaNNIndex(t.TempDir(), 4, 1)
	if err != nil {
		t.Fatalf("NewScaNNIndex() error = %v", err)
	}
	index.Destroy()

	stats := index.Statistics()
	if stats.Status != IndexStateNoInit {
		t.Fatalf("Status = %q, want %q", stats.Status, IndexStateNoInit)
	}
	if stats.VecDim != 4 {
		t.Fatalf("VecDim = %d, want 4", stats.VecDim)
	}
}
