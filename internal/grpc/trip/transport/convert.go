package transport

import (
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/epif4nov/template/internal/domain/trip"
	pb "github.com/epif4nov/template/internal/generated/trip/v1"
)

func UUID(value, field string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, &trip.ValidationError{
			Field:  field,
			Reason: "invalid UUID",
		}
	}
	return id, nil
}

func Coordinates(value *pb.Coordinates, field string) (trip.Coordinates, error) {
	if value == nil {
		return trip.Coordinates{}, &trip.ValidationError{
			Field:  field,
			Reason: "required",
		}
	}
	return trip.Coordinates{
		Latitude:  value.Latitude,
		Longitude: value.Longitude,
	}, nil
}

func Time(value *timestamppb.Timestamp, field string) (time.Time, error) {
	if value == nil || value.CheckValid() != nil {
		return time.Time{}, &trip.ValidationError{
			Field:  field,
			Reason: "invalid timestamp",
		}
	}
	return value.AsTime(), nil
}

func Timestamp(value *time.Time) *timestamppb.Timestamp {
	if value == nil || value.IsZero() {
		return nil
	}
	return timestamppb.New(*value)
}

func Point(value trip.Coordinates) *pb.Coordinates {
	return &pb.Coordinates{
		Latitude:  value.Latitude,
		Longitude: value.Longitude,
	}
}

func Trip(value *trip.Trip) *pb.Trip {
	if value == nil {
		return nil
	}

	started := value.StartedAt()
	state := pb.TripStatus_TRIP_STATUS_UNSPECIFIED

	switch value.Status() {
	case trip.StatusActive:
		state = pb.TripStatus_TRIP_STATUS_ACTIVE
	case trip.StatusCompleted:
		state = pb.TripStatus_TRIP_STATUS_COMPLETED
	}

	return &pb.Trip{
		Id:             value.ID().String(),
		UserId:         value.UserID().String(),
		DriverId:       value.DriverID().String(),
		StartPoint:     Point(value.StartPoint()),
		EndPoint:       Point(value.EndPoint()),
		Price:          value.Price(),
		Status:         state,
		StartedAt:      Timestamp(&started),
		FinishedAt:     Timestamp(value.FinishedAt()),
		LastPositionAt: Timestamp(value.LastPositionAt()),
	}
}

func Position(value trip.Position) *pb.Position {
	return &pb.Position{
		Id:          value.ID,
		TripId:      value.TripID.String(),
		Coordinates: Point(value.Coordinates),
		RecordedAt:  Timestamp(&value.RecordedAt),
	}
}
