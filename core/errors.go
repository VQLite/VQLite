package core

import vqlerrors "vqlite/errors"

func ErrInvalidArgument(format string, args ...any) error {
	return vqlerrors.New(vqlerrors.InvalidArgument, format, args...)
}

func ErrNotFound(format string, args ...any) error {
	return vqlerrors.New(vqlerrors.NotFound, format, args...)
}

func ErrAlreadyExists(format string, args ...any) error {
	return vqlerrors.New(vqlerrors.AlreadyExists, format, args...)
}

func ErrConflict(format string, args ...any) error {
	return vqlerrors.New(vqlerrors.Conflict, format, args...)
}

func ErrUnavailable(format string, args ...any) error {
	return vqlerrors.New(vqlerrors.Unavailable, format, args...)
}

func ErrInternal(format string, args ...any) error {
	return vqlerrors.New(vqlerrors.Internal, format, args...)
}

func WrapInternal(err error, format string, args ...any) error {
	return vqlerrors.Wrap(vqlerrors.Internal, err, format, args...)
}
