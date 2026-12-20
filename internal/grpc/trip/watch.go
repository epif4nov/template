package tripgrpc

import (
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/epif4nov/template/internal/domain/trip"
	pb "github.com/epif4nov/template/internal/generated/trip/v1"
	"github.com/epif4nov/template/internal/grpc/trip/transport"
	"github.com/epif4nov/template/internal/grpc/trip/watch"
)

func subscriptionError(sub *watch.Subscription) error {
	if errors.Is(sub.Err(), watch.ErrSlowSubscriber) {
		return status.Error(
			codes.ResourceExhausted,
			"subscriber buffer overflow",
		)
	}

	return nil
}

func (s *Server) WatchTripPositions(
	req *pb.WatchTripPositionsRequest,
	stream pb.TripService_WatchTripPositionsServer,
) error {
	ctx := stream.Context()

	id, err := transport.UUID(req.GetTripId(), "trip_id")
	if err != nil {
		return s.mapError(ctx, err)
	}

	sub, err := s.positionHub.Subscribe(id)
	if err != nil {
		return status.Error(codes.Unavailable, "service shutting down")
	}
	defer sub.Close()

	value, err := s.get(ctx, id)
	if err != nil {
		return s.mapError(ctx, err)
	}

	select {
	case <-sub.Done():
		return subscriptionError(sub)
	default:
	}

	if value.Status() != trip.StatusActive {
		return s.mapError(ctx, trip.ErrTripCompleted)
	}

	if err := stream.SendHeader(
		metadata.Pairs("watch-ready", "true"),
	); err != nil {
		return err
	}

	for {
		select {
		case <-ctx.Done():
			return status.FromContextError(ctx.Err()).Err()

		case <-sub.Done():
			return subscriptionError(sub)

		default:
		}

		select {
		case <-ctx.Done():
			return status.FromContextError(ctx.Err()).Err()

		case <-sub.Done():
			return subscriptionError(sub)

		case position := <-sub.Positions():
			if err := sendPosition(stream, sub, position); err != nil {
				return err
			}
		}
	}
}

func sendPosition(
	stream pb.TripService_WatchTripPositionsServer,
	sub *watch.Subscription,
	position trip.Position,
) error {
	select {
	case <-sub.Done():
		return subscriptionError(sub)
	default:
	}

	result := make(chan error, 1)

	go func() {
		result <- stream.Send(transport.Position(position))
	}()

	select {
	case err := <-result:
		return err

	case <-stream.Context().Done():
		return status.FromContextError(stream.Context().Err()).Err()

	case <-sub.Done():
		return subscriptionError(sub)
	}
}
