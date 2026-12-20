package syncs

// Change is one thing a sync did, or would do, or could not do. A watch
// streams them as they happen and a run lists them in its result.
type Change struct {
	ID       string `json:"id,omitempty"`
	Folder   string `json:"folder,omitempty"`
	Event    string `json:"event"`
	Path     string `json:"path,omitempty"`
	From     string `json:"from,omitempty"`
	Side     string `json:"side,omitempty"`
	Bytes    int64  `json:"bytes,omitempty"`
	Copy     string `json:"copy,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Error    string `json:"error,omitempty"`
	Retrying bool   `json:"retrying,omitempty"`
	Files    int    `json:"files,omitempty"`
	First    bool   `json:"first,omitempty"`
}

// What a change says happened.
const (
	Uploaded   = "uploaded"
	Downloaded = "downloaded"
	Moved      = "moved"
	Trashed    = "trashed"
	Conflicted = "conflict"
	Skipped    = "skipped"
	Failed     = "failed"
	Halted     = "stopped"
	Caught     = "in_sync"
	// Compared is a dry run's word for a file on both sides whose contents
	// decide what happens to it.
	Compared = "compare"
)

// Where a change happened.
const (
	Here  = "local"
	Drive = "drive"
)

// Why a sync stopped, or failed.
const (
	FolderMissing   = "folder_missing"
	NotMounted      = "not_mounted"
	DriveFolderGone = "drive_folder_gone"
	Network         = "network"
	Proton          = "proton"
)

// Outcome is how one run of one sync ended.
type Outcome struct {
	ID      string   `json:"id"`
	Folder  string   `json:"folder"`
	Path    string   `json:"path"`
	Outcome string   `json:"outcome"`
	Reason  string   `json:"reason,omitempty"`
	Error   string   `json:"error,omitempty"`
	Changes []Change `json:"changes"`
	Files   int      `json:"-"`
}

// How a run of a sync ended.
const (
	EndedInSync  = "in_sync"
	EndedFailed  = "failed"
	EndedStopped = "stopped"
	EndedBusy    = "busy"
)
