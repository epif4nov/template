package watch

import (
	"errors"
	"sync"

	"github.com/google/uuid"

	"github.com/epif4nov/template/internal/domain/trip"
)

var (
	ErrSlowSubscriber = errors.New("subscriber buffer overflow")
	ErrHubClosed      = errors.New("position hub closed")
)

type Hub struct {
	operationLocks [64]sync.Mutex
	mu             sync.Mutex
	subscribers    map[uuid.UUID]map[*Subscription]struct{}
	bufferSize     int
	closed         bool
}

type Subscription struct {
	hub       *Hub
	tripID    uuid.UUID
	positions chan trip.Position
	done      chan struct{}
	err       error
}

func NewHub(bufferSize int) *Hub {
	if bufferSize < 1 {
		bufferSize = 1
	}

	return &Hub{
		subscribers: make(map[uuid.UUID]map[*Subscription]struct{}),
		bufferSize:  bufferSize,
	}
}

func (h *Hub) Subscribe(tripID uuid.UUID) (*Subscription, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closed {
		return nil, ErrHubClosed
	}

	sub := &Subscription{
		hub:       h,
		tripID:    tripID,
		positions: make(chan trip.Position, h.bufferSize),
		done:      make(chan struct{}),
	}

	if h.subscribers[tripID] == nil {
		h.subscribers[tripID] = make(map[*Subscription]struct{})
	}

	h.subscribers[tripID][sub] = struct{}{}

	return sub, nil
}

func (h *Hub) Publish(tripID uuid.UUID, position trip.Position) {
	h.mu.Lock()
	defer h.mu.Unlock()

	for sub := range h.subscribers[tripID] {
		select {
		case sub.positions <- position:
		default:
			h.removeLocked(sub, ErrSlowSubscriber)
		}
	}
}

func (h *Hub) Finish(tripID uuid.UUID) {
	h.mu.Lock()
	defer h.mu.Unlock()

	for sub := range h.subscribers[tripID] {
		h.removeLocked(sub, nil)
	}
}

func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.closed = true

	for _, subscribers := range h.subscribers {
		for sub := range subscribers {
			h.removeLocked(sub, nil)
		}
	}
}

func (h *Hub) removeLocked(sub *Subscription, err error) {
	subscribers := h.subscribers[sub.tripID]

	if _, exists := subscribers[sub]; !exists {
		return
	}

	delete(subscribers, sub)

	if len(subscribers) == 0 {
		delete(h.subscribers, sub.tripID)
	}

	sub.err = err
	close(sub.done)
}

func (s *Subscription) Positions() <-chan trip.Position {
	return s.positions
}

func (s *Subscription) Done() <-chan struct{} {
	return s.done
}

func (s *Subscription) Err() error {
	select {
	case <-s.done:
		return s.err
	default:
		return nil
	}
}

func (s *Subscription) Close() {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()

	s.hub.removeLocked(s, nil)
}

func (h *Hub) lockTrip(id uuid.UUID) func() {
	lock := &h.operationLocks[int(id[0])%len(h.operationLocks)]
	lock.Lock()
	return lock.Unlock
}
