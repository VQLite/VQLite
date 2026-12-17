package grpc_handlers

import (
	vqlerrors "vqlite/errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func grpcError(prefix string, err error) error {
	if err == nil {
		return nil
	}
	return status.Errorf(grpcCodeForError(err), "%s: %v", prefix, err)
}

func grpcCodeForError(err error) codes.Code {
	if err == nil {
		return codes.OK
	}
	switch vqlerrors.KindOf(err) {
	case vqlerrors.InvalidArgument:
		return codes.InvalidArgument
	case vqlerrors.NotFound:
		return codes.NotFound
	case vqlerrors.AlreadyExists:
		return codes.AlreadyExists
	case vqlerrors.Conflict:
		return codes.FailedPrecondition
	case vqlerrors.Unavailable:
		return codes.Unavailable
	default:
		return codes.Internal
	}
}
