package core

import "testing"

func TestSegmentMetadataGetByIDReturnsCopy(t *testing.T) {
	sm := NewSegmentMetadata()
	sm.Add(&Metadata{Vqid: "doc-1", Data: []byte(`{"title":"first"}`)})

	got := sm.GetByid(0)
	if got == nil {
		t.Fatal("expected metadata")
	}
	got.Vqid = "changed"
	got.Data[0] = '['

	again := sm.GetByid(0)
	if again == nil {
		t.Fatal("expected metadata on second read")
	}
	if again.Vqid != "doc-1" {
		t.Fatalf("Vqid = %q, want doc-1", again.Vqid)
	}
	if string(again.Data) != `{"title":"first"}` {
		t.Fatalf("Data = %q, want original JSON", string(again.Data))
	}
}

func TestSegmentMetadataGetByVqidReturnsCopy(t *testing.T) {
	sm := NewSegmentMetadata()
	sm.Add(&Metadata{Vqid: "doc-1", Data: []byte(`{"title":"first"}`)})

	got := sm.GetByVqid("doc-1")
	if got == nil {
		t.Fatal("expected metadata")
	}
	got.Vqid = "changed"
	got.Data[0] = '['

	again := sm.GetByVqid("doc-1")
	if again == nil {
		t.Fatal("expected metadata on second read")
	}
	if again.Vqid != "doc-1" {
		t.Fatalf("Vqid = %q, want doc-1", again.Vqid)
	}
	if string(again.Data) != `{"title":"first"}` {
		t.Fatalf("Data = %q, want original JSON", string(again.Data))
	}
}

func TestSegmentMetadataMissingReads(t *testing.T) {
	sm := NewSegmentMetadata()
	sm.Add(&Metadata{Vqid: "doc-1", Data: []byte(`{"title":"first"}`)})

	if got := sm.GetByid(1); got != nil {
		t.Fatalf("GetByid(1) = %#v, want nil", got)
	}
	if got := sm.GetByVqid("missing"); got != nil {
		t.Fatalf("GetByVqid(missing) = %#v, want nil", got)
	}
}

func TestSegmentMetadataDeleteByVqid(t *testing.T) {
	sm := NewSegmentMetadata()
	sm.Add(&Metadata{Vqid: "doc-1", Data: []byte(`{"title":"first"}`)})
	sm.Add(nil)

	if !sm.DeleteByVqid("doc-1") {
		t.Fatal("DeleteByVqid(doc-1) = false, want true")
	}
	if got := sm.GetByVqid("doc-1"); got != nil {
		t.Fatalf("deleted metadata = %#v, want nil", got)
	}
	if sm.DeleteByVqid("missing") {
		t.Fatal("DeleteByVqid(missing) = true, want false")
	}
	if got := sm.Size(); got != 2 {
		t.Fatalf("Size() = %d, want 2 because deletes leave tombstones", got)
	}
}

func TestSegmentMetadataUpdate(t *testing.T) {
	sm := NewSegmentMetadata()
	sm.Add(&Metadata{Vqid: "doc-1", Data: []byte(`{"title":"first"}`)})
	sm.Add(&Metadata{Vqid: "doc-1", Data: []byte(`{"title":"duplicate"}`)})
	sm.Add(&Metadata{Vqid: "doc-2", Data: []byte(`{"title":"other"}`)})
	sm.Add(nil)

	if got := sm.Update("doc-1", map[string]interface{}{"title": "updated"}); got != 2 {
		t.Fatalf("Update(doc-1) = %d, want 2", got)
	}
	if got := sm.Update("missing", map[string]interface{}{"title": "nope"}); got != 0 {
		t.Fatalf("Update(missing) = %d, want 0", got)
	}

	first := sm.GetByid(0)
	if string(first.Data) != `{"title":"updated"}` {
		t.Fatalf("updated data = %q", string(first.Data))
	}
	other := sm.GetByVqid("doc-2")
	if string(other.Data) != `{"title":"other"}` {
		t.Fatalf("other data changed = %q", string(other.Data))
	}
}
