package kafka

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/epif4nov/template/internal/domain/trip"
)

const TripCompleted = "trip.completed"

type TripCompletedEvent struct {
	EventID    uuid.UUID `json:"event_id"`
	EventType  string    `json:"event_type"`
	TripID     uuid.UUID `json:"trip_id"`
	UserID     uuid.UUID `json:"user_id"`
	DriverID   uuid.UUID `json:"driver_id"`
	Price      int64     `json:"price"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
	OccurredAt time.Time `json:"occurred_at"`
}

func CompletedRecord(
	topic string,
	value *trip.Trip,
	now time.Time,
) (*kgo.Record, error) {
	if value == nil ||
		value.Status() != trip.StatusCompleted ||
		value.FinishedAt() == nil {
		return nil, fmt.Errorf("trip must be completed")
	}

	event := TripCompletedEvent{
		EventID:    uuid.New(),
		EventType:  TripCompleted,
		TripID:     value.ID(),
		UserID:     value.UserID(),
		DriverID:   value.DriverID(),
		Price:      value.Price(),
		StartedAt:  value.StartedAt().UTC(),
		FinishedAt: value.FinishedAt().UTC(),
		OccurredAt: now.UTC(),
	}

	body, err := json.Marshal(event)
	if err != nil {
		return nil, err
	}

	return &kgo.Record{
		Topic: topic,
		Key:   []byte(event.TripID.String()),
		Value: body,
		Headers: []kgo.RecordHeader{
			{
				Key:   "event_type",
				Value: []byte(event.EventType),
			},
			{
				Key:   "event_id",
				Value: []byte(event.EventID.String()),
			},
			{
				Key:   "content-type",
				Value: []byte("application/json"),
			},
		},
	}, nil
}
