package core

import "testing"

func TestCollectionListCRUDAndSnapshot(t *testing.T) {
	list := CollectionList{Collections: make(map[string]*Collection)}
	first := &Collection{Name: "first", Dim: 3}
	second := &Collection{Name: "second", Dim: 4}

	list.Add(first)
	list.Add(second)

	if got := list.Len(); got != 2 {
		t.Fatalf("Len() = %d, want 2", got)
	}
	if got, ok := list.Get("first"); !ok || got != first {
		t.Fatalf("Get(first) = %#v, %v; want first, true", got, ok)
	}

	snapshot := list.List()
	if len(snapshot) != 2 {
		t.Fatalf("len(List()) = %d, want 2", len(snapshot))
	}
	snapshot[0] = &Collection{Name: "changed"}
	if got, _ := list.Get("first"); got != first {
		t.Fatalf("mutating snapshot changed collection list")
	}

	list.Delete("first")
	if _, ok := list.Get("first"); ok {
		t.Fatal("first should be deleted")
	}
	if got := list.Len(); got != 1 {
		t.Fatalf("Len() after delete = %d, want 1", got)
	}
}
