package transport

import (
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/epif4nov/template/internal/domain/trip"
)

func MapError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, trip.ErrInvalidTrip):
		return status.Error(codes.InvalidArgument, "invalid request")
	case errors.Is(err, trip.ErrTripNotFound):
		return status.Error(codes.NotFound, "trip not found")
	case errors.Is(err, trip.ErrTripCompleted):
		return status.Error(codes.FailedPrecondition, "trip completed")
	case errors.Is(err, trip.ErrDriverBusy):
		return status.Error(codes.AlreadyExists, "driver busy")
	default:
		return status.Error(codes.Internal, "internal server error")
	}
}
