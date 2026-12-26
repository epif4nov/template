//go:build integration

package kafka_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/epif4nov/template/internal/consumer/tripcommands"
	"github.com/epif4nov/template/internal/domain/trip"
	"github.com/epif4nov/template/internal/infra/kafka"
	"github.com/epif4nov/template/internal/infra/postgres/transaction"
	repository "github.com/epif4nov/template/internal/repository/trip"
	"github.com/epif4nov/template/internal/usecase/trip/create"
	"github.com/epif4nov/template/internal/usecase/trip/finish"
)

func TestKafkaIntegration(t *testing.T) {
	brokers := os.Getenv("BROKER_BROKERS")
	database := os.Getenv("DATABASE_URL")

	if brokers == "" || database == "" {
		t.Fatal("BROKER_BROKERS and DATABASE_URL are required")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(), 90*time.Second,
	)
	defer cancel()

	pool, err := pgxpool.New(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		t.Fatal(err)
	}

	suffix := uuid.NewString()

	commands := "test.commands." + suffix
	events := "test.events." + suffix
	dlq := "test.dlq." + suffix
	group := "test.group." + suffix

	client, err := kgo.NewClient(
		kgo.SeedBrokers(strings.Split(brokers, ",")...),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	admin := kadm.NewClient(client)

	defer func() {
		cleanup, stop := context.WithTimeout(
			context.Background(), 10*time.Second,
		)
		defer stop()
		_, _ = admin.DeleteTopics(
			cleanup, commands, events, dlq,
		)
	}()

	for _, topic := range []string{commands, events, dlq} {
		if _, err := admin.CreateTopic(
			ctx, 3, 1, nil, topic,
		); err != nil {
			t.Fatal(err)
		}
	}

	logger := slog.Default()
	tp := tracenoop.NewTracerProvider()
	mp := metricnoop.NewMeterProvider()

	repo := repository.New(pool)
	tx := transaction.NewManager(pool, 5*time.Second)

	createUC := create.New(repo, tx, time.Now)
	finishUC := finish.New(repo, tx, time.Now)

	producer, err := kafka.NewProducer(
		brokers, events, logger, tp, mp,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer producer.Close()

	commandID := uuid.New()
	userID := uuid.New()
	driverID := uuid.New()

	defer func() {
		cleanup, stop := context.WithTimeout(
			context.Background(), 5*time.Second,
		)
		defer stop()

		_, _ = pool.Exec(cleanup,
			"DELETE FROM trips WHERE driver_id = $1",
			driverID,
		)
	}()

	handler := tripcommands.New(
		pool, tx, createUC.Execute, nil,
	)

	consumer, err := kafka.NewConsumer(
		brokers, commands, group, dlq,
		handler, producer, logger, tp, mp,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer consumer.Close()

	consumer.Start(ctx)

	defer func() {
		shutdown, stop := context.WithTimeout(
			context.Background(), 20*time.Second,
		)
		defer stop()
		if err := consumer.Stop(shutdown); err != nil {
			t.Error(err)
		}
	}()

	body, err := json.Marshal(map[string]any{
		"command_id": commandID.String(),
		"user_id":    userID.String(),
		"driver_id":  driverID.String(),
		"start_point": map[string]float64{
			"latitude":  56,
			"longitude": 60,
		},
		"end_point": map[string]float64{
			"latitude":  57,
			"longitude": 61,
		},
		"price":     1450,
		"issued_at": time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, payload := range [][]byte{
		body, body, []byte(`{"broken":true}`),
	} {
		err := client.ProduceSync(ctx, &kgo.Record{
			Topic: commands,
			Key:   []byte(driverID.String()),
			Value: payload,
		}).FirstErr()
		if err != nil {
			t.Fatal(err)
		}
	}

	reader, err := kgo.NewClient(
		kgo.SeedBrokers(strings.Split(brokers, ",")...),
		kgo.ConsumeTopics(dlq, events),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()

	readRecord := func(topic string) *kgo.Record {
		t.Helper()

		for ctx.Err() == nil {
			fetches := reader.PollRecords(ctx, 10)

			for _, record := range fetches.Records() {
				if record.Topic == topic {
					return record
				}
			}
		}

		t.Fatalf("no message in %s", topic)
		return nil
	}

	broken := readRecord(dlq)

	if string(broken.Value) != `{"broken":true}` {
		t.Fatal("incorrect DLQ message")
	}

	var tripID uuid.UUID

	err = pool.QueryRow(ctx,
		`SELECT trip_id FROM processed_commands
		 WHERE command_id = $1`,
		commandID,
	).Scan(&tripID)
	if err != nil {
		t.Fatal(err)
	}

	var count int

	err = pool.QueryRow(ctx,
		"SELECT COUNT(*) FROM trips WHERE driver_id = $1",
		driverID,
	).Scan(&count)

	if err != nil || count != 1 {
		t.Fatalf("idempotency failed: count=%d, err=%v",
			count, err)
	}

	usecase := kafka.Finish{
		Next:      finishUC,
		Publisher: producer,
	}

	value, err := usecase.Execute(ctx, tripID)
	if err != nil {
		t.Fatal(err)
	}

	if value.Status() != trip.StatusCompleted {
		t.Fatal("trip is not completed")
	}

	record := readRecord(events)

	var event kafka.TripCompletedEvent
	if err := json.Unmarshal(record.Value, &event); err != nil {
		t.Fatal(err)
	}

	if event.TripID != tripID ||
		event.EventType != "trip.completed" ||
		event.Price != 1450 {
		t.Fatalf("incorrect event: %+v", event)
	}

	t.Log("Kafka integration: create, duplicate, DLQ and completed event OK")
}
