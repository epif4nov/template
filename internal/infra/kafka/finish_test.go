package kafka

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/epif4nov/template/internal/domain/trip"
)

type finishStub struct {
	value *trip.Trip
	err   error
}

func (s finishStub) Execute(
	context.Context, uuid.UUID,
) (*trip.Trip, error) {
	return s.value, s.err
}

type publisherStub struct {
	calls int
	err   error
}

func (s *publisherStub) PublishCompleted(
	context.Context, *trip.Trip,
) error {
	s.calls++
	return s.err
}

func TestFinishWithUnavailableBroker(t *testing.T) {
	now := time.Now()

	value, err := trip.New(
		uuid.New(), uuid.New(),
		trip.Coordinates{}, trip.Coordinates{},
		1450, now,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := value.Finish(now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	publisher := &publisherStub{
		err: errors.New("broker unavailable"),
	}

	usecase := Finish{
		Next:      finishStub{value: value},
		Publisher: publisher,
	}

	result, err := usecase.Execute(
		context.Background(), value.ID(),
	)

	if err != nil ||
		result.Status() != trip.StatusCompleted ||
		publisher.calls != 1 {
		t.Fatal("publish failure affected completed trip")
	}
}

func TestFinishDoesNotPublishOnFailure(t *testing.T) {
	publisher := &publisherStub{}

	usecase := Finish{
		Next:      finishStub{err: trip.ErrTripNotFound},
		Publisher: publisher,
	}

	_, err := usecase.Execute(
		context.Background(), uuid.New(),
	)

	if !errors.Is(err, trip.ErrTripNotFound) ||
		publisher.calls != 0 {
		t.Fatal("event published after failed finish")
	}
}
