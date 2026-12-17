package errors

import (
	stderrors "errors"
	"fmt"
	"testing"
)

func TestKindOfPreservesWrappedErrorKind(t *testing.T) {
	base := New(NotFound, "collection %s not found", "docs")
	wrapped := fmt.Errorf("lookup failed: %w", base)

	if got := KindOf(wrapped); got != NotFound {
		t.Fatalf("KindOf() = %q, want %q", got, NotFound)
	}
	if got := Code(wrapped); got != "not_found" {
		t.Fatalf("Code() = %q, want not_found", got)
	}
	if got := Message(wrapped); got != "lookup failed: collection docs not found" {
		t.Fatalf("Message() = %q", got)
	}
}

func TestWrapKeepsCauseAndKind(t *testing.T) {
	cause := stderrors.New("disk full")
	err := Wrap(Unavailable, cause, "dump failed")

	if !stderrors.Is(err, cause) {
		t.Fatalf("expected wrapped error to keep cause")
	}
	if got := KindOf(err); got != Unavailable {
		t.Fatalf("KindOf() = %q, want %q", got, Unavailable)
	}
	if got := err.Error(); got != "dump failed" {
		t.Fatalf("Error() = %q, want dump failed", got)
	}
}

func TestKindOfPlainErrorDefaultsToInternal(t *testing.T) {
	if got := KindOf(stderrors.New("boom")); got != Internal {
		t.Fatalf("KindOf() = %q, want %q", got, Internal)
	}
	if got := KindOf(nil); got != "" {
		t.Fatalf("KindOf(nil) = %q, want empty kind", got)
	}
}
