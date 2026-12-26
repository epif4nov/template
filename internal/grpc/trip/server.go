package tripgrpc

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/epif4nov/template/internal/domain/trip"
	pb "github.com/epif4nov/template/internal/generated/trip/v1"
	"github.com/epif4nov/template/internal/grpc/trip/addposition"
	"github.com/epif4nov/template/internal/grpc/trip/create"
	"github.com/epif4nov/template/internal/grpc/trip/finish"
	"github.com/epif4nov/template/internal/grpc/trip/get"
	"github.com/epif4nov/template/internal/grpc/trip/listpositions"
	"github.com/epif4nov/template/internal/grpc/trip/transport"
	"github.com/epif4nov/template/internal/grpc/trip/watch"
	createuc "github.com/epif4nov/template/internal/usecase/trip/create"
	saveuc "github.com/epif4nov/template/internal/usecase/trip/positions/save"
)

type Server struct {
	pb.UnimplementedTripServiceServer

	positionHub *watch.Hub

	logger *slog.Logger
	create func(context.Context, createuc.Input) (*trip.Trip, error)
	get    func(context.Context, uuid.UUID) (*trip.Trip, error)
	finish func(context.Context, uuid.UUID) (*trip.Trip, error)
	save   func(context.Context, saveuc.Input) (*saveuc.Position, error)
	list   func(context.Context, uuid.UUID) ([]trip.Position, error)
}

func New(
	positionHub *watch.Hub,
	logger *slog.Logger,
	createFn func(context.Context, createuc.Input) (*trip.Trip, error),
	getFn func(context.Context, uuid.UUID) (*trip.Trip, error),
	finishFn func(context.Context, uuid.UUID) (*trip.Trip, error),
	saveFn func(context.Context, saveuc.Input) (*saveuc.Position, error),
	listFn func(context.Context, uuid.UUID) ([]trip.Position, error),
) *Server {
	return &Server{
		positionHub: positionHub,
		logger:      logger,
		create:      createFn,
		get:         getFn,
		finish:      finishFn,
		save:        saveFn,
		list:        listFn,
	}
}

func (s *Server) mapError(ctx context.Context, err error) error {
	mapped := transport.MapError(err)
	if status.Code(mapped) == codes.Internal {
		s.logger.ErrorContext(ctx, "gRPC operation failed", "error", err)
	}
	return mapped
}

func (s *Server) CreateTrip(ctx context.Context, req *pb.CreateTripRequest) (*pb.Trip, error) {
	value, err := create.Handle(ctx, req, s.create)
	return value, s.mapError(ctx, err)
}

func (s *Server) GetTrip(ctx context.Context, req *pb.GetTripRequest) (*pb.Trip, error) {
	value, err := get.Handle(ctx, req, s.get)
	return value, s.mapError(ctx, err)
}

func (s *Server) FinishTrip(ctx context.Context, req *pb.FinishTripRequest) (*pb.Trip, error) {
	value, err := finish.Handle(ctx, req, s.finish)
	return value, s.mapError(ctx, err)
}

func (s *Server) AddPosition(ctx context.Context, req *pb.AddPositionRequest) (*pb.Position, error) {
	value, err := addposition.Handle(ctx, req, s.save)
	return value, s.mapError(ctx, err)
}

func (s *Server) ListPositions(ctx context.Context, req *pb.ListPositionsRequest) (*pb.ListPositionsResponse, error) {
	value, err := listpositions.Handle(ctx, req, s.list)
	return value, s.mapError(ctx, err)
}
