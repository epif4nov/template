package watch

import (
	"context"

	"github.com/google/uuid"

	"github.com/epif4nov/template/internal/domain/trip"
	saveuc "github.com/epif4nov/template/internal/usecase/trip/positions/save"
)

type SaveUseCase interface {
	Execute(context.Context, saveuc.Input) (*saveuc.Position, error)
}

type FinishUseCase interface {
	Execute(context.Context, uuid.UUID) (*trip.Trip, error)
}

type Save struct {
	Next SaveUseCase
	Hub  *Hub
}

func (s Save) Execute(
	ctx context.Context,
	input saveuc.Input,
) (*saveuc.Position, error) {
	unlock := s.Hub.lockTrip(input.TripID)
	defer unlock()

	value, err := s.Next.Execute(ctx, input)
	if err != nil {
		return nil, err
	}

	s.Hub.Publish(input.TripID, trip.Position{
		ID:     value.ID,
		TripID: value.TripID,
		Coordinates: trip.Coordinates{
			Latitude:  value.Latitude,
			Longitude: value.Longitude,
		},
		RecordedAt: value.RecordedAt,
	})

	return value, nil
}

type Finish struct {
	Next FinishUseCase
	Hub  *Hub
}

func (f Finish) Execute(
	ctx context.Context,
	id uuid.UUID,
) (*trip.Trip, error) {
	unlock := f.Hub.lockTrip(id)
	defer unlock()

	value, err := f.Next.Execute(ctx, id)
	if err != nil {
		return nil, err
	}

	f.Hub.Finish(id)

	return value, nil
}
