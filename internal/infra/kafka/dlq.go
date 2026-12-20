package kafka

import (
	"strconv"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

func DLQRecord(
	topic string,
	original *kgo.Record,
	reason string,
	err error,
) *kgo.Record {
	headers := append(
		[]kgo.RecordHeader(nil),
		original.Headers...,
	)

	headers = append(headers,
		kgo.RecordHeader{
			Key:   "dlq.reason",
			Value: []byte(reason),
		},
		kgo.RecordHeader{
			Key:   "dlq.error",
			Value: []byte(err.Error()),
		},
		kgo.RecordHeader{
			Key:   "dlq.original_topic",
			Value: []byte(original.Topic),
		},
		kgo.RecordHeader{
			Key:   "dlq.original_partition",
			Value: []byte(strconv.Itoa(int(original.Partition))),
		},
		kgo.RecordHeader{
			Key:   "dlq.original_offset",
			Value: []byte(strconv.FormatInt(original.Offset, 10)),
		},
		kgo.RecordHeader{
			Key:   "dlq.occurred_at",
			Value: []byte(time.Now().UTC().Format(time.RFC3339)),
		},
	)

	return &kgo.Record{
		Topic:   topic,
		Key:     original.Key,
		Value:   original.Value,
		Headers: headers,
	}
}
