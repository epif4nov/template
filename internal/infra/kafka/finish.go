package kafka

import (
	"context"

	"github.com/google/uuid"

	"github.com/epif4nov/template/internal/domain/trip"
)

type FinishUseCase interface {
	Execute(context.Context, uuid.UUID) (*trip.Trip, error)
}

type CompletedPublisher interface {
	PublishCompleted(context.Context, *trip.Trip) error
}

type Finish struct {
	Next      FinishUseCase
	Publisher CompletedPublisher
}

func (f Finish) Execute(
	ctx context.Context,
	id uuid.UUID,
) (*trip.Trip, error) {
	value, err := f.Next.Execute(ctx, id)
	if err != nil {
		return nil, err
	}

	// Публикуем событие после подтверждения транзакции.
	// Ошибка Kafka не отменяет завершение поездки.
	_ = f.Publisher.PublishCompleted(
		context.WithoutCancel(ctx), value,
	)

	return value, nil
}
