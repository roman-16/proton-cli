package drive

import (
	"context"
	"fmt"

	"github.com/roman-16/proton-cli/internal/proton"
)

// maxDrain is how many pages of the event feed one catching up reads before
// the caller gets to act on them.
const maxDrain = 50

// The volume feed's event types, as Proton numbers them.
const (
	eventDelete = 0
	eventCreate = 1
	eventUpdate = 2
	eventRename = 3
)

// volumeEvents is one page of a volume's event feed: what changed since a
// cursor, where the feed stands after it, whether more follows, and whether
// the cursor was too old for Proton to answer from.
type volumeEvents struct {
	EventID string
	More    int
	Refresh int
	Events  []struct {
		EventType int
		Link      Link
	}
}

// volumeEventPage reads the page of a volume's feed after cursor. The index and
// every sync follow the feed through it, each from a cursor of its own.
func (s *Service) volumeEventPage(ctx context.Context, volumeID, cursor string) (volumeEvents, error) {
	var page volumeEvents
	err := s.C.Decode(ctx, proton.Request{
		Method: "GET",
		Path:   fmt.Sprintf("/drive/volumes/%s/events/%s", volumeID, cursor),
	}, &page)
	return page, err
}

func (s *Service) latestVolumeEvent(ctx context.Context, volumeID string) (string, error) {
	var r struct{ EventID string }
	if err := s.C.Decode(ctx, proton.Request{
		Method: "GET", Path: fmt.Sprintf("/drive/volumes/%s/events/latest", volumeID),
	}, &r); err != nil {
		return "", err
	}
	return r.EventID, nil
}
