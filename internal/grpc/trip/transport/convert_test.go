package transport

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/epif4nov/template/internal/domain/trip"
	pb "github.com/epif4nov/template/internal/generated/trip/v1"
)

func TestCoordinatesConversion(t *testing.T) {
	point := trip.Coordinates{
		Latitude:  56.8389,
		Longitude: 60.6057,
	}

	got, err := Coordinates(Point(point), "point")
	if err != nil || got != point {
		t.Fatalf("conversion failed: %v, %v", got, err)
	}

	if _, err := Coordinates(nil, "point"); err == nil {
		t.Fatal("nil coordinates accepted")
	}
}

func TestTimestampConversion(t *testing.T) {
	now := time.Now().UTC()

	got, err := Time(Timestamp(&now), "time")
	if err != nil || !got.Equal(now) {
		t.Fatalf("incorrect timestamp: %v, %v", got, err)
	}

	zero := time.Time{}

	if Timestamp(nil) != nil || Timestamp(&zero) != nil {
		t.Fatal("nil or zero timestamp converted incorrectly")
	}

	if _, err := Time(nil, "time"); err == nil {
		t.Fatal("nil timestamp accepted")
	}

	if _, err := Time(&timestamppb.Timestamp{
		Nanos: -1,
	}, "time"); err == nil {
		t.Fatal("invalid timestamp accepted")
	}
}

func TestTripConversion(t *testing.T) {
	now := time.Now().UTC()

	value, err := trip.New(
		uuid.New(), uuid.New(),
		trip.Coordinates{Latitude: 56, Longitude: 60},
		trip.Coordinates{Latitude: 57, Longitude: 61},
		1450, now,
	)
	if err != nil {
		t.Fatal(err)
	}

	got := Trip(value)

	if got.GetId() != value.ID().String() ||
		got.GetUserId() != value.UserID().String() ||
		got.GetDriverId() != value.DriverID().String() ||
		got.GetPrice() != value.Price() ||
		got.GetStatus() != pb.TripStatus_TRIP_STATUS_ACTIVE ||
		got.GetFinishedAt() != nil ||
		got.GetLastPositionAt() != nil ||
		!got.GetStartedAt().AsTime().Equal(now) {
		t.Fatal("incorrect active trip conversion")
	}

	if err := value.Finish(now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	got = Trip(value)

	if got.GetStatus() != pb.TripStatus_TRIP_STATUS_COMPLETED ||
		!got.GetFinishedAt().AsTime().Equal(now.Add(time.Minute)) {
		t.Fatal("incorrect completed trip conversion")
	}

	if Trip(nil) != nil {
		t.Fatal("nil trip conversion failed")
	}
}
