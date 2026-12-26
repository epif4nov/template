package tripcommands

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/epif4nov/template/internal/domain/trip"
	"github.com/epif4nov/template/internal/infra/postgres/transaction"
	"github.com/epif4nov/template/internal/usecase/trip/create"
)

type Coordinates struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

type CreateTripCommand struct {
	CommandID uuid.UUID    `json:"command_id"`
	UserID    uuid.UUID    `json:"user_id"`
	DriverID  uuid.UUID    `json:"driver_id"`
	Start     *Coordinates `json:"start_point"`
	End       *Coordinates `json:"end_point"`
	Price     *int64       `json:"price"`
	IssuedAt  time.Time    `json:"issued_at"`
}

func Decode(body []byte) (CreateTripCommand, error) {
	var cmd CreateTripCommand

	if err := json.Unmarshal(body, &cmd); err != nil {
		return cmd, fmt.Errorf("decode command: %w", err)
	}

	if cmd.CommandID == uuid.Nil ||
		cmd.UserID == uuid.Nil ||
		cmd.DriverID == uuid.Nil ||
		cmd.Start == nil ||
		cmd.End == nil ||
		cmd.Start.Latitude == nil ||
		cmd.Start.Longitude == nil ||
		cmd.End.Latitude == nil ||
		cmd.End.Longitude == nil ||
		cmd.Price == nil ||
		cmd.IssuedAt.IsZero() {
		return cmd, fmt.Errorf("missing required command fields")
	}

	return cmd, nil
}

type Handler struct {
	pool      *pgxpool.Pool
	tx        transaction.TxManager
	create    func(context.Context, create.Input) (*trip.Trip, error)
	onCreated func(context.Context, *trip.Trip)
}

func New(
	pool *pgxpool.Pool,
	tx transaction.TxManager,
	createFn func(context.Context, create.Input) (*trip.Trip, error),
	onCreated func(context.Context, *trip.Trip),
) *Handler {
	return &Handler{
		pool:      pool,
		tx:        tx,
		create:    createFn,
		onCreated: onCreated,
	}
}

func (h *Handler) Handle(
	ctx context.Context,
	body []byte,
) (string, error) {
	cmd, err := Decode(body)
	if err != nil {
		return "", err
	}

	result := "ok"
	var created *trip.Trip

	err = h.tx.Do(ctx, func(txCtx context.Context) error {
		db := transaction.Executor(txCtx, h.pool)

		// Сериализуем обработку одинаковых command_id.
		_, err := db.Exec(txCtx,
			`SELECT pg_advisory_xact_lock(
				hashtextextended($1::text, 0)
			)`,
			cmd.CommandID.String(),
		)
		if err != nil {
			return err
		}

		var exists bool

		err = db.QueryRow(txCtx,
			`SELECT EXISTS(
				SELECT 1 FROM processed_commands
				WHERE command_id = $1
			)`,
			cmd.CommandID,
		).Scan(&exists)
		if err != nil {
			return err
		}

		if exists {
			result = "duplicate"
			return nil
		}

		created, err = h.create(txCtx, create.Input{
			UserID:   cmd.UserID,
			DriverID: cmd.DriverID,
			StartPoint: trip.Coordinates{
				Latitude:  *cmd.Start.Latitude,
				Longitude: *cmd.Start.Longitude,
			},
			EndPoint: trip.Coordinates{
				Latitude:  *cmd.End.Latitude,
				Longitude: *cmd.End.Longitude,
			},
			Price: *cmd.Price,
		})
		if err != nil {
			return err
		}

		_, err = db.Exec(txCtx,
			`INSERT INTO processed_commands
				(command_id, trip_id)
			 VALUES ($1, $2)`,
			cmd.CommandID,
			created.ID(),
		)

		return err
	})
	if err != nil {
		return "", err
	}

	if result == "ok" && h.onCreated != nil {
		h.onCreated(ctx, created)
	}

	return result, nil
}
