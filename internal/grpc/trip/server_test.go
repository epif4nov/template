package tripgrpc

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/epif4nov/template/internal/domain/trip"
	pb "github.com/epif4nov/template/internal/generated/trip/v1"
	"github.com/epif4nov/template/internal/grpc/trip/watch"
	createuc "github.com/epif4nov/template/internal/usecase/trip/create"
	saveuc "github.com/epif4nov/template/internal/usecase/trip/positions/save"
)

func TestTripServiceMethods(t *testing.T) {
	ctx := context.Background()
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

	point := &pb.Coordinates{
		Latitude:  56,
		Longitude: 60,
	}

	tests := []struct {
		name string
		err  error
		code codes.Code
	}{
		{"success", nil, codes.OK},
		{"validation", trip.ErrInvalidTrip, codes.InvalidArgument},
		{"not_found", trip.ErrTripNotFound, codes.NotFound},
		{"completed", trip.ErrTripCompleted, codes.FailedPrecondition},
		{"driver_busy", trip.ErrDriverBusy, codes.AlreadyExists},
		{"internal", errors.New("db error"), codes.Internal},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := New(watch.NewHub(16),
				slog.Default(),
				func(_ context.Context, input createuc.Input) (*trip.Trip, error) {
					if input.Price != 1450 || input.UserID != value.UserID() {
						t.Fatal("incorrect create input")
					}
					return value, tt.err
				},
				func(_ context.Context, id uuid.UUID) (*trip.Trip, error) {
					if id != value.ID() {
						t.Fatal("incorrect trip ID")
					}
					return value, tt.err
				},
				func(_ context.Context, id uuid.UUID) (*trip.Trip, error) {
					return value, tt.err
				},
				func(_ context.Context, input saveuc.Input) (*saveuc.Position, error) {
					return &saveuc.Position{
						ID:         1,
						TripID:     input.TripID,
						Latitude:   input.Latitude,
						Longitude:  input.Longitude,
						RecordedAt: input.RecordedAt,
					}, tt.err
				},
				func(_ context.Context, id uuid.UUID) ([]trip.Position, error) {
					return []trip.Position{{
						ID:          1,
						TripID:      id,
						Coordinates: value.StartPoint(),
						RecordedAt:  now,
					}}, tt.err
				},
			)

			check := func(method string, err error) {
				t.Helper()
				if status.Code(err) != tt.code {
					t.Errorf("%s: got %v, want %v",
						method, status.Code(err), tt.code)
				}
			}

			created, err := server.CreateTrip(ctx, &pb.CreateTripRequest{
				UserId:     value.UserID().String(),
				DriverId:   value.DriverID().String(),
				StartPoint: point,
				EndPoint:   point,
				Price:      1450,
			})
			check("CreateTrip", err)

			got, err := server.GetTrip(ctx, &pb.GetTripRequest{
				TripId: value.ID().String(),
			})
			check("GetTrip", err)

			finished, err := server.FinishTrip(ctx, &pb.FinishTripRequest{
				TripId: value.ID().String(),
			})
			check("FinishTrip", err)

			position, err := server.AddPosition(ctx, &pb.AddPositionRequest{
				TripId:      value.ID().String(),
				Coordinates: point,
				RecordedAt:  timestamppb.New(now),
			})
			check("AddPosition", err)

			list, err := server.ListPositions(ctx, &pb.ListPositionsRequest{
				TripId: value.ID().String(),
			})
			check("ListPositions", err)

			if tt.err == nil {
				if created.GetId() != value.ID().String() ||
					got.GetId() != value.ID().String() ||
					finished.GetId() != value.ID().String() ||
					position.GetId() != 1 ||
					len(list.GetPositions()) != 1 {
					t.Fatal("incorrect response")
				}
			}
		})
	}
}
