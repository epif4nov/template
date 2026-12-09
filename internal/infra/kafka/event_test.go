package kafka

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/epif4nov/template/internal/domain/trip"
)

func TestCompletedRecord(t *testing.T) {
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

	if err := value.Finish(now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	record, err := CompletedRecord(
		"trip.events.v1", value, now.Add(time.Minute),
	)
	if err != nil {
		t.Fatal(err)
	}

	var event TripCompletedEvent
	if err := json.Unmarshal(record.Value, &event); err != nil {
		t.Fatal(err)
	}

	if record.Topic != "trip.events.v1" ||
		string(record.Key) != value.ID().String() ||
		event.TripID != value.ID() ||
		event.UserID != value.UserID() ||
		event.DriverID != value.DriverID() ||
		event.EventID == uuid.Nil ||
		event.EventType != "trip.completed" ||
		event.Price != 1450 ||
		!event.StartedAt.Equal(now) ||
		!event.FinishedAt.Equal(now.Add(time.Minute)) {
		t.Fatalf("incorrect event: %+v", event)
	}

	headers := map[string]string{}
	for _, h := range record.Headers {
		headers[h.Key] = string(h.Value)
	}

	if headers["event_id"] != event.EventID.String() ||
		headers["event_type"] != "trip.completed" ||
		headers["content-type"] != "application/json" {
		t.Fatalf("incorrect headers: %v", headers)
	}
}

func TestCompletedRecordRejectsActiveTrip(t *testing.T) {
	value, err := trip.New(
		uuid.New(), uuid.New(),
		trip.Coordinates{}, trip.Coordinates{},
		100, time.Now(),
	)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := CompletedRecord(
		"trip.events.v1", value, time.Now(),
	); err == nil {
		t.Fatal("expected error for active trip")
	}
}

func TestDLQRecord(t *testing.T) {
	original := &kgo.Record{
		Topic:     "trip.commands.v1",
		Partition: 1,
		Offset:    42,
		Key:       []byte("driver"),
		Value:     []byte(`{"broken":true}`),
	}

	record := DLQRecord(
		"trip.commands.v1.dlq",
		original,
		"processing_error",
		errors.New("invalid command"),
	)

	if record.Topic != "trip.commands.v1.dlq" ||
		string(record.Key) != string(original.Key) ||
		string(record.Value) != string(original.Value) {
		t.Fatal("original message was changed")
	}

	headers := map[string]string{}
	for _, h := range record.Headers {
		headers[h.Key] = string(h.Value)
	}

	expected := map[string]string{
		"dlq.reason":             "processing_error",
		"dlq.error":              "invalid command",
		"dlq.original_topic":     "trip.commands.v1",
		"dlq.original_partition": "1",
		"dlq.original_offset":    "42",
	}

	for key, value := range expected {
		if headers[key] != value {
			t.Fatalf("incorrect header %s", key)
		}
	}

	if _, err := time.Parse(
		time.RFC3339, headers["dlq.occurred_at"],
	); err != nil {
		t.Fatal(err)
	}
}
