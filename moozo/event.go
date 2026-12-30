package moozo

import (
	"time"

	"github.com/google/uuid"
)

// EventStatus is where an event is in its lifecycle.
type EventStatus string

const (
	EventStatusActive    EventStatus = "active"
	EventStatusCancelled EventStatus = "cancelled"
)

// EventStatuses lists every status a stored event may have, in the order the
// collection validator declares them.
var EventStatuses = []EventStatus{EventStatusActive, EventStatusCancelled}

// Event is an occasion an organizer plans. Its guests, settings and service
// requests are stored on their own.
type Event struct {
	ID          uuid.UUID
	OrganizerID uuid.UUID
	Title       string
	Description string
	// StartDate and EndDate are calendar days, held as midnight UTC.
	// EndDate is never before StartDate.
	StartDate time.Time
	EndDate   time.Time
	Status    EventStatus
	CreatedAt time.Time
	UpdatedAt time.Time
}
