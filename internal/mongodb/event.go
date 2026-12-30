package mongodb

import (
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"

	"moozo/moozo"
)

const EventsCollectionName = "events"

// eventDocument is moozo.Event as stored in the events collection; its fields
// must match schemas/events.json.
type eventDocument struct {
	ID          bson.Binary `bson:"_id"`
	OrganizerID bson.Binary `bson:"organizer_id"`
	Title       string      `bson:"title"`
	Description string      `bson:"description"`
	StartDate   time.Time   `bson:"start_date"`
	EndDate     time.Time   `bson:"end_date"`
	Status      string      `bson:"status"`
	CreatedAt   time.Time   `bson:"created_at"`
	UpdatedAt   time.Time   `bson:"updated_at"`
}

func newEventDocument(e *moozo.Event) eventDocument {
	return eventDocument{
		ID:          uuidID(e.ID),
		OrganizerID: uuidID(e.OrganizerID),
		Title:       e.Title,
		Description: e.Description,
		StartDate:   e.StartDate,
		EndDate:     e.EndDate,
		Status:      string(e.Status),
		CreatedAt:   e.CreatedAt,
		UpdatedAt:   e.UpdatedAt,
	}
}

func (d eventDocument) toEvent() (*moozo.Event, error) {
	id, err := uuid.FromBytes(d.ID.Data)
	if err != nil {
		return nil, fmt.Errorf("event _id: %w", err)
	}
	organizerID, err := uuid.FromBytes(d.OrganizerID.Data)
	if err != nil {
		return nil, fmt.Errorf("event organizer_id: %w", err)
	}
	return &moozo.Event{
		ID:          id,
		OrganizerID: organizerID,
		Title:       d.Title,
		Description: d.Description,
		StartDate:   d.StartDate,
		EndDate:     d.EndDate,
		Status:      moozo.EventStatus(d.Status),
		CreatedAt:   d.CreatedAt,
		UpdatedAt:   d.UpdatedAt,
	}, nil
}
