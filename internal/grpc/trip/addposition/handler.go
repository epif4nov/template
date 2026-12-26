package addposition

import (
	"context"

	"github.com/epif4nov/template/internal/domain/trip"
	pb "github.com/epif4nov/template/internal/generated/trip/v1"
	"github.com/epif4nov/template/internal/grpc/trip/transport"
	uc "github.com/epif4nov/template/internal/usecase/trip/positions/save"
)

func Handle(ctx context.Context, req *pb.AddPositionRequest,
	execute func(context.Context, uc.Input) (*uc.Position, error),
) (*pb.Position, error) {
	id, err := transport.UUID(req.GetTripId(), "trip_id")
	if err != nil {
		return nil, err
	}
	point, err := transport.Coordinates(req.GetCoordinates(), "coordinates")
	if err != nil {
		return nil, err
	}
	recorded, err := transport.Time(req.GetRecordedAt(), "recorded_at")
	if err != nil {
		return nil, err
	}
	value, err := execute(ctx, uc.Input{
		TripID:     id,
		Latitude:   point.Latitude,
		Longitude:  point.Longitude,
		RecordedAt: recorded,
	})
	if err != nil {
		return nil, err
	}
	return transport.Position(trip.Position{
		ID:     value.ID,
		TripID: value.TripID,
		Coordinates: trip.Coordinates{
			Latitude:  value.Latitude,
			Longitude: value.Longitude,
		},
		RecordedAt: value.RecordedAt,
	}), nil
}
