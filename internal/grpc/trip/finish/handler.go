package finish

import (
	"context"

	"github.com/google/uuid"

	"github.com/epif4nov/template/internal/domain/trip"
	pb "github.com/epif4nov/template/internal/generated/trip/v1"
	"github.com/epif4nov/template/internal/grpc/trip/transport"
)

func Handle(ctx context.Context, req *pb.FinishTripRequest,
	execute func(context.Context, uuid.UUID) (*trip.Trip, error),
) (*pb.Trip, error) {
	id, err := transport.UUID(req.GetTripId(), "trip_id")
	if err != nil {
		return nil, err
	}
	value, err := execute(ctx, id)
	return transport.Trip(value), err
}
