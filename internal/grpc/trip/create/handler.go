package create

import (
	"context"

	"github.com/epif4nov/template/internal/domain/trip"
	pb "github.com/epif4nov/template/internal/generated/trip/v1"
	"github.com/epif4nov/template/internal/grpc/trip/transport"
	uc "github.com/epif4nov/template/internal/usecase/trip/create"
)

func Handle(ctx context.Context, req *pb.CreateTripRequest,
	execute func(context.Context, uc.Input) (*trip.Trip, error),
) (*pb.Trip, error) {
	userID, err := transport.UUID(req.GetUserId(), "user_id")
	if err != nil {
		return nil, err
	}
	driverID, err := transport.UUID(req.GetDriverId(), "driver_id")
	if err != nil {
		return nil, err
	}
	start, err := transport.Coordinates(req.GetStartPoint(), "start_point")
	if err != nil {
		return nil, err
	}
	end, err := transport.Coordinates(req.GetEndPoint(), "end_point")
	if err != nil {
		return nil, err
	}
	value, err := execute(ctx, uc.Input{
		UserID:     userID,
		DriverID:   driverID,
		StartPoint: start,
		EndPoint:   end,
		Price:      req.GetPrice(),
	})
	return transport.Trip(value), err
}
