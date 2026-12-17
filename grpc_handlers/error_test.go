package grpc_handlers

import (
	"errors"
	"testing"
	vqlerrors "vqlite/errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestGRPCCodeForError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want codes.Code
	}{
		{name: "nil", err: nil, want: codes.OK},
		{name: "invalid argument", err: vqlerrors.New(vqlerrors.InvalidArgument, "bad request"), want: codes.InvalidArgument},
		{name: "not found", err: vqlerrors.New(vqlerrors.NotFound, "missing"), want: codes.NotFound},
		{name: "already exists", err: vqlerrors.New(vqlerrors.AlreadyExists, "exists"), want: codes.AlreadyExists},
		{name: "conflict", err: vqlerrors.New(vqlerrors.Conflict, "busy"), want: codes.FailedPrecondition},
		{name: "unavailable", err: vqlerrors.New(vqlerrors.Unavailable, "loading"), want: codes.Unavailable},
		{name: "plain error", err: errors.New("boom"), want: codes.Internal},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := grpcCodeForError(tt.err); got != tt.want {
				t.Fatalf("grpcCodeForError() = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestGRPCErrorUsesMappedCodeAndPrefix(t *testing.T) {
	err := grpcError("search failed", vqlerrors.New(vqlerrors.Unavailable, "search index timeout"))

	if got := status.Code(err); got != codes.Unavailable {
		t.Fatalf("status.Code() = %s, want %s", got, codes.Unavailable)
	}
	if got := status.Convert(err).Message(); got != "search failed: search index timeout" {
		t.Fatalf("status message = %q", got)
	}
}
