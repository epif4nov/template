package transport

import (
	"errors"
	"fmt"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/epif4nov/template/internal/domain/trip"
)

func TestMapError(t *testing.T) {
	tests := []struct {
		err  error
		want codes.Code
	}{
		{nil, codes.OK},
		{trip.ErrInvalidTrip, codes.InvalidArgument},
		{trip.ErrTripNotFound, codes.NotFound},
		{trip.ErrTripCompleted, codes.FailedPrecondition},
		{trip.ErrDriverBusy, codes.AlreadyExists},
		{errors.New("database failure"), codes.Internal},
		{
			fmt.Errorf("wrapped: %w", trip.ErrTripNotFound),
			codes.NotFound,
		},
	}

	for _, tt := range tests {
		if got := status.Code(MapError(tt.err)); got != tt.want {
			t.Errorf("error %v: got %v, want %v",
				tt.err, got, tt.want)
		}
	}
}
