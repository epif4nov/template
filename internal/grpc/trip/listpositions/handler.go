package listpositions

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/epif4nov/template/internal/domain/trip"
	pb "github.com/epif4nov/template/internal/generated/trip/v1"
	"github.com/epif4nov/template/internal/grpc/trip/transport"
)

func Handle(ctx context.Context, req *pb.ListPositionsRequest,
	execute func(context.Context, uuid.UUID) ([]trip.Position, error),
) (*pb.ListPositionsResponse, error) {
	id, err := transport.UUID(req.GetTripId(), "trip_id")
	if err != nil {
		return nil, err
	}
	var from, to time.Time

	if req.GetFrom() != nil {
		from, err = transport.Time(req.GetFrom(), "from")
		if err != nil {
			return nil, err
		}
	}
	if req.GetTo() != nil {
		to, err = transport.Time(req.GetTo(), "to")
		if err != nil {
			return nil, err
		}
	}
	if req.GetFrom() != nil && req.GetTo() != nil && from.After(to) {
		return nil, &trip.ValidationError{
			Field: "from", Reason: "must not be after to",
		}
	}
	if req.GetLimit() < 0 {
		return nil, &trip.ValidationError{
			Field: "limit", Reason: "must not be negative",
		}
	}
	values, err := execute(ctx, id)
	if err != nil {
		return nil, err
	}

	result := &pb.ListPositionsResponse{}
	for _, value := range values {
		if req.GetFrom() != nil && value.RecordedAt.Before(from) {
			continue
		}
		if req.GetTo() != nil && value.RecordedAt.After(to) {
			continue
		}
		result.Positions = append(result.Positions, transport.Position(value))
		if req.GetLimit() > 0 && len(result.Positions) >= int(req.GetLimit()) {
			break
		}
	}
	return result, nil
}
