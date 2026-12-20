package kafka

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/attribute"
	otelcodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

type CommandHandler interface {
	Handle(context.Context, []byte) (string, error)
}

type Consumer struct {
	brokers string
	topic   string
	group   string
	dlq     string

	handler  CommandHandler
	producer *Producer
	logger   *slog.Logger
	tracer   trace.Tracer

	consumed     metric.Int64Counter
	registration metric.Registration

	cancel context.CancelFunc
	done   chan struct{}
}

func NewConsumer(
	brokers, topic, group, dlq string,
	handler CommandHandler,
	producer *Producer,
	logger *slog.Logger,
	tp trace.TracerProvider,
	mp metric.MeterProvider,
) (*Consumer, error) {
	meter := mp.Meter("tripgo/kafka")

	consumed, err := meter.Int64Counter(
		"tripgo.commands.consumed",
	)
	if err != nil {
		return nil, err
	}

	lag, err := meter.Int64ObservableGauge(
		"tripgo.consumer.lag",
	)
	if err != nil {
		return nil, err
	}

	admin := kadm.NewClient(producer.client)

	registration, err := meter.RegisterCallback(
		func(ctx context.Context, observer metric.Observer) error {
			ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()

			groups, err := admin.Lag(ctx, group)
			if err != nil {
				return err
			}

			value, ok := groups[group]
			if !ok {
				return nil
			}

			if err := value.Error(); err != nil {
				return err
			}

			var total int64

			for _, partition := range value.Lag[topic] {
				if partition.Err != nil {
					return partition.Err
				}

				if partition.Lag >= 0 {
					total += partition.Lag
				}
			}

			observer.ObserveInt64(lag, total)
			return nil
		},
		lag,
	)
	if err != nil {
		return nil, err
	}

	return &Consumer{
		brokers:      brokers,
		topic:        topic,
		group:        group,
		dlq:          dlq,
		handler:      handler,
		producer:     producer,
		logger:       logger,
		tracer:       tp.Tracer("tripgo/kafka"),
		consumed:     consumed,
		registration: registration,
		done:         make(chan struct{}),
	}, nil
}

func (c *Consumer) Start(ctx context.Context) {
	ctx, c.cancel = context.WithCancel(ctx)

	go func() {
		defer close(c.done)

		for ctx.Err() == nil {
			if err := c.run(ctx); err != nil && ctx.Err() == nil {
				c.logger.ErrorContext(ctx,
					"consumer session failed",
					"error", err,
				)
			}

			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
		}
	}()
}

func (c *Consumer) run(ctx context.Context) error {
	client, err := kgo.NewClient(
		kgo.SeedBrokers(strings.Split(c.brokers, ",")...),
		kgo.ConsumerGroup(c.group),
		kgo.ConsumeTopics(c.topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(),
	)
	if err != nil {
		return err
	}

	defer client.CloseAllowingRebalance()

	for ctx.Err() == nil {
		fetches := client.PollRecords(ctx, 8)

		if fetches.IsClientClosed() {
			return fmt.Errorf("consumer client closed")
		}

		for _, fetchErr := range fetches.Errors() {
			if ctx.Err() == nil {
				c.logger.WarnContext(ctx,
					"kafka fetch failed",
					"error", fetchErr.Err,
				)
			}
		}

		// Максимум четыре партиции одновременно.
		semaphore := make(chan struct{}, 4)

		var wg sync.WaitGroup
		var mu sync.Mutex
		var commits []*kgo.Record
		var failed bool

		fetches.EachPartition(func(p kgo.FetchTopicPartition) {
			if len(p.Records) == 0 {
				return
			}

			wg.Add(1)

			go func(records []*kgo.Record) {
				defer wg.Done()

				semaphore <- struct{}{}
				defer func() { <-semaphore }()

				var last *kgo.Record

				// Внутри партиции сохраняем порядок.
				for _, record := range records {
					if ctx.Err() != nil {
						break
					}

					err := c.process(
						context.WithoutCancel(ctx),
						record,
					)
					if err != nil {
						mu.Lock()
						failed = true
						mu.Unlock()
						break
					}

					last = record
				}

				if last != nil {
					mu.Lock()
					commits = append(commits, last)
					mu.Unlock()
				}
			}(p.Records)
		})

		wg.Wait()

		// Коммитим только непрерывно обработанные записи.
		if len(commits) > 0 {
			commitCtx, cancel := context.WithTimeout(
				context.WithoutCancel(ctx),
				3*time.Second,
			)

			err := client.CommitRecords(commitCtx, commits...)
			cancel()

			if err != nil {
				client.AllowRebalance()
				return fmt.Errorf("commit offsets: %w", err)
			}
		}

		client.AllowRebalance()

		if failed {
			// Не перескакиваем через сообщение, если DLQ недоступна.
			// Новая сессия продолжит с подтверждённого offset.
			return fmt.Errorf("message delivery to DLQ failed")
		}
	}

	return nil
}

func (c *Consumer) process(
	ctx context.Context,
	record *kgo.Record,
) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	carrier := propagation.MapCarrier{}

	for _, header := range record.Headers {
		carrier[header.Key] = string(header.Value)
	}

	ctx = propagation.TraceContext{}.Extract(ctx, carrier)

	ctx, span := c.tracer.Start(
		ctx, "consume",
		trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(
			attribute.String("messaging.system", "kafka"),
			attribute.String("messaging.destination.name", record.Topic),
		),
	)
	defer span.End()

	result, err := c.handler.Handle(ctx, record.Value)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, "command failed")

		processingErr := err

		dlqRecord := DLQRecord(
			c.dlq, record, "processing_error", processingErr,
		)

		publishErr := c.producer.Publish(
			context.WithoutCancel(ctx),
			dlqRecord,
		)

		if publishErr != nil {
			c.logger.ErrorContext(ctx,
				"failed to publish command to DLQ",
				"topic", record.Topic,
				"partition", record.Partition,
				"offset", record.Offset,
				"processing_error", processingErr,
				"publish_error", publishErr,
			)
			return publishErr
		}

		c.logger.InfoContext(ctx,
			"command sent to DLQ",
			"topic", record.Topic,
			"partition", record.Partition,
			"offset", record.Offset,
			"error", processingErr,
		)

		result = "dlq"
	}

	c.consumed.Add(ctx, 1, metric.WithAttributes(
		attribute.String("result", result),
	))

	c.logger.InfoContext(ctx,
		"command processed",
		"result", result,
		"partition", record.Partition,
		"offset", record.Offset,
	)

	return nil
}

func (c *Consumer) Stop(ctx context.Context) error {
	if c.cancel == nil {
		return nil
	}

	c.cancel()

	select {
	case <-c.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Consumer) Close() {
	_ = c.registration.Unregister()
}
