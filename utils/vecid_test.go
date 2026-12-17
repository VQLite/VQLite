package utils

import "testing"

func TestEncodeDecodeVectorIdRoundTrip(t *testing.T) {
	encoded, err := EncodeVectorId(123, 456)
	if err != nil {
		t.Fatalf("EncodeVectorId() error = %v", err)
	}
	docID, extra := DecodeVectorId(encoded)
	if docID != 123 || extra != 456 {
		t.Fatalf("DecodeVectorId() = (%d, %d), want (123, 456)", docID, extra)
	}
}

func TestEncodeVectorIdRejectsLargeValues(t *testing.T) {
	if _, err := EncodeVectorId(MaxUint32+1, 1); err == nil {
		t.Fatal("expected error for large doc id")
	}
	if _, err := EncodeVectorId(1, MaxUint32+1); err == nil {
		t.Fatal("expected error for large extra")
	}
}
