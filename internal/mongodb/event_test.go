package mongodb

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"moozo/internal/mongodb/mongotest"
	"moozo/internal/mongodb/schemas"
	"moozo/moozo"
)

func newEvent() *moozo.Event {
	now := time.Now().UTC().Truncate(time.Millisecond)
	start := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
	return &moozo.Event{
		ID:          uuid.Must(uuid.NewV7()),
		OrganizerID: uuid.Must(uuid.NewV7()),
		Title:       "Wedding",
		Description: "",
		StartDate:   start,
		EndDate:     start.AddDate(0, 0, 1),
		Status:      moozo.EventStatusActive,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
}

// TestEventsValidator stores events through eventDocument and checks the
// collection's $jsonSchema accepts them, rejects invalid ones, and that an
// accepted event reads back unchanged.
func TestEventsValidator(t *testing.T) {
	cases := map[string]struct {
		edit    func(e *moozo.Event)
		invalid bool
	}{
		"active event":    {},
		"cancelled event": {edit: func(e *moozo.Event) { e.Status = moozo.EventStatusCancelled }},
		"title too short": {edit: func(e *moozo.Event) { e.Title = "ab" }, invalid: true},
		"unknown status":  {edit: func(e *moozo.Event) { e.Status = "archived" }, invalid: true},
	}

	db := mongotest.NewDatabase(t)
	if err := schemas.Init(t.Context(), db); err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	events := db.Collection(EventsCollectionName)

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			want := newEvent()
			if tc.edit != nil {
				tc.edit(want)
			}

			_, err := events.InsertOne(t.Context(), newEventDocument(want))
			if tc.invalid {
				var se mongo.ServerError
				if !errors.As(err, &se) || !se.HasErrorCode(documentValidationFailure) {
					t.Fatalf("InsertOne() error = %v, want a document validation failure", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("InsertOne() error = %v", err)
			}

			var d eventDocument
			if err := events.FindOne(t.Context(), bson.D{{Key: "_id", Value: uuidID(want.ID)}}).Decode(&d); err != nil {
				t.Fatalf("FindOne() error = %v", err)
			}
			got, err := d.toEvent()
			if err != nil {
				t.Fatalf("toEvent() error = %v", err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("stored event = %+v, want %+v", got, want)
			}
		})
	}
}
