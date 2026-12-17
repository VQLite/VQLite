package core

import (
	stderrors "errors"
	"testing"
	vqlerrors "vqlite/errors"
)

func TestCoreErrorHelpers(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want vqlerrors.Kind
	}{
		{name: "invalid argument", err: ErrInvalidArgument("bad %s", "input"), want: vqlerrors.InvalidArgument},
		{name: "not found", err: ErrNotFound("missing"), want: vqlerrors.NotFound},
		{name: "already exists", err: ErrAlreadyExists("exists"), want: vqlerrors.AlreadyExists},
		{name: "conflict", err: ErrConflict("conflict"), want: vqlerrors.Conflict},
		{name: "unavailable", err: ErrUnavailable("busy"), want: vqlerrors.Unavailable},
		{name: "internal", err: ErrInternal("boom"), want: vqlerrors.Internal},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertErrorKind(t, tt.err, tt.want)
		})
	}
}

func TestWrapInternalPreservesCause(t *testing.T) {
	cause := stderrors.New("disk failed")
	err := WrapInternal(cause, "load metadata")

	assertErrorKind(t, err, vqlerrors.Internal)
	if !stderrors.Is(err, cause) {
		t.Fatalf("wrapped error does not preserve cause: %v", err)
	}
	if got := err.Error(); got != "load metadata" {
		t.Fatalf("Error() = %q, want load metadata", got)
	}
}
