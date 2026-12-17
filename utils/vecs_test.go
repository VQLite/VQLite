package utils

import (
	"math"
	"reflect"
	"testing"
)

func TestNormalizeVec(t *testing.T) {
	vec := []float32{3, 4}
	NormalizeVec(2, vec)

	if math.Abs(float64(vec[0])-0.6) > 1e-6 {
		t.Fatalf("vec[0] = %f, want 0.6", vec[0])
	}
	if math.Abs(float64(vec[1])-0.8) > 1e-6 {
		t.Fatalf("vec[1] = %f, want 0.8", vec[1])
	}
}

func TestFlattenFloat32Slice(t *testing.T) {
	got := FlattenFloat32Slice([][]float32{{1, 2}, {}, {3}})
	want := []float32{1, 2, 3}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("FlattenFloat32Slice() = %#v, want %#v", got, want)
	}
}
