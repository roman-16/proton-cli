package drive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/roman-16/proton-cli/internal/proton"
)

// SetInstallation names this installation to Proton on every upload, as the
// ClientUID its own apps send, so an upload stopped halfway is recognisably ours
// to clear the next time and nobody else's is ever touched.
func (s *Service) SetInstallation(id func() string) { s.installation = id }

func (s *Service) clientUID() any {
	if s.installation == nil {
		return nil
	}
	if id := s.installation(); id != "" {
		return id
	}
	return nil
}

// clash is what Proton says about a name an upload found taken.
type clash struct {
	LinkID          string `json:"ConflictLinkID"`
	RevisionID      string `json:"ConflictRevisionID"`
	DraftRevisionID string `json:"ConflictDraftRevisionID"`
	DraftClientUID  string `json:"ConflictDraftClientUID"`
}

func clashOf(err error) (clash, bool) {
	var apiErr *proton.APIError
	if !errors.As(err, &apiErr) || !proton.AlreadyExists(err) {
		return clash{}, false
	}
	var body struct{ Details clash }
	if json.Unmarshal(apiErr.RawBody, &body) != nil {
		return clash{}, false
	}
	return body.Details, true
}

// ours reports whether the clash is an unfinished upload of this installation.
func (s *Service) ours(c clash) bool {
	own, _ := s.clientUID().(string)
	return c.DraftRevisionID != "" && own != "" && c.DraftClientUID == own
}

// clearDraft removes an unfinished upload of ours that holds a name: the whole
// file when it never had a finished revision, or the unfinished revision of a
// file that did. It reports whether the name is free now.
func (s *Service) clearDraft(ctx context.Context, dc *Context, c clash) (bool, error) {
	slog.DebugContext(ctx, "drive: an unfinished upload of this installation holds the name, and is cleared",
		"link", c.LinkID, "count", boolCount(c.RevisionID == ""))
	if c.RevisionID == "" {
		return true, s.deleteDraftFile(ctx, dc, c.LinkID)
	}
	return false, s.deleteDraftRevision(ctx, dc, c.LinkID, c.DraftRevisionID)
}

func (s *Service) deleteDraftFile(ctx context.Context, dc *Context, linkID string) error {
	_, err := s.linkBatches(ctx, []string{linkID}, func(batch []string) proton.Request {
		return proton.Request{
			Method: "POST", Path: fmt.Sprintf("/drive/v2/volumes/%s/delete_multiple", dc.VolumeID),
			Body: map[string]any{"LinkIDs": batch},
		}
	})
	return err
}

func (s *Service) deleteDraftRevision(ctx context.Context, dc *Context, linkID, revisionID string) error {
	return s.C.Decode(ctx, proton.Request{
		Method: "DELETE",
		Path:   fmt.Sprintf("/drive/v2/volumes/%s/files/%s/revisions/%s", dc.VolumeID, linkID, revisionID),
	}, nil)
}

// abandon clears what an upload that failed left behind, the way Proton's own
// clients do. It runs on after the upload's context ends, briefly, because a
// stop is the most common reason an upload fails; whatever it cannot clear is
// cleared by the next upload of the name.
func (s *Service) abandon(ctx context.Context, dc *Context, plan *UploadPlan, linkID, revisionID string) {
	if dc.Public() || linkID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), abandonFor)
	defer cancel()
	var err error
	if plan.Revision {
		err = s.deleteDraftRevision(ctx, dc, linkID, revisionID)
	} else {
		err = s.deleteDraftFile(ctx, dc, linkID)
	}
	if err != nil {
		// Recorded and not counted: the upload's own failure is what the caller
		// reports, and the next upload of the name clears this one.
		slog.DebugContext(ctx, "drive: an unfinished upload could not be cleared", "link", linkID, "error", err)
	}
}

const abandonFor = 10 * time.Second
