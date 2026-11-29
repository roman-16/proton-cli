package drive

import (
	stdctx "context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/roman-16/proton-cli/internal/cli/kit"
	drivesvc "github.com/roman-16/proton-cli/internal/service/drive"
	"github.com/roman-16/proton-cli/internal/ui"
	"github.com/roman-16/proton-cli/internal/units"
	"github.com/spf13/cobra"
)

func photosCmd() *cobra.Command {
	c := &cobra.Command{Use: "photos", Short: "Your photo library"}
	c.AddCommand(photosListCmd(), photosUploadCmd(), photosDownloadCmd(),
		photoTagVerb("favorite", "Mark photos as favourites", ui.Favorited),
		photoTagVerb("unfavorite", "Remove photos from favourites", ui.Unfavorited),
		photosRemoveCmd("trash", "Move photos to the trash", ui.Trashed, false),
		photosRemoveCmd("delete", "Delete photos permanently", ui.Deleted, true),
		albumsCmd(), photosLinksCmd(), shareCmd(photosShared()))
	return c
}

func photoColumns() []ui.Column[drivesvc.Photo] {
	return []ui.Column[drivesvc.Photo]{
		{Header: "ID", ID: true, Cell: func(p drivesvc.Photo) string { return p.LinkID }},
		{Header: "CAPTURED", Cell: func(p drivesvc.Photo) string { return units.Time(p.CaptureTime) }},
		{Header: "TAGS", Flex: true, Cell: func(p drivesvc.Photo) string {
			return strings.Join(p.Tags, ", ")
		}},
	}
}

func photosListCmd() *cobra.Command {
	var held kit.Held[drivesvc.Photo]
	var album string
	tag := photoTag("Show only photos with this tag")
	c := &cobra.Command{
		Use:   "list",
		Short: "List photos",
		RunE: kit.Run(nil, func(c *kit.Invocation) error {
			dc, err := photosContext(c)
			if err != nil {
				return err
			}
			photos, err := photosIn(c, dc, album, tag)
			if err != nil {
				return err
			}
			return listPhotos(c, &held, photos)
		}),
	}
	tag.Register(c)
	c.Flags().StringVar(&album, "album", "", "Show only what is in this album, by name or ID")
	held.Register(c, "photos",
		kit.Key[drivesvc.Photo]{Name: "captured", Less: func(a, b drivesvc.Photo) int {
			return kit.Ints(a.CaptureTime, b.CaptureTime)
		}},
	)
	return c
}

func photoTag(usage string) *kit.Enum {
	return &kit.Enum{
		Name: "tag", Usage: usage,
		Values: []string{"favorites", "screenshots", "videos", "live-photos",
			"motion-photos", "selfies", "portraits", "bursts", "panoramas", "raw"},
	}
}

func photosIn(c *kit.Invocation, dc *drivesvc.Context, album string, tag *kit.Enum) ([]drivesvc.Photo, error) {
	if album != "" {
		ref, err := kit.Expand(c.App, album)
		if err != nil {
			return nil, err
		}
		named, err := albumList(c, dc).Find(c.Ctx, ref)
		if err != nil {
			return nil, err
		}
		return c.App.Drive.AlbumItems(c.Ctx, dc, named.LinkID)
	}
	tagID, filter := 0, false
	if tag.Set() {
		name, err := tag.Value()
		if err != nil {
			return nil, err
		}
		id, err := drivesvc.ParseTag(name)
		if err != nil {
			return nil, err
		}
		tagID, filter = id, true
	}
	return c.App.Drive.PhotosList(c.Ctx, dc, tagID, filter)
}

func listPhotos(c *kit.Invocation, held *kit.Held[drivesvc.Photo], photos []drivesvc.Photo) error {
	return held.Answer(c, ui.TableSpec[drivesvc.Photo]{
		Noun: "photos", Columns: photoColumns(),
	}, photos)
}

func photosUploadCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "upload SRC",
		Short: "Upload a photo to the library",
		Long: "Upload a photo to the library.\n\n" +
			"A photo the library already holds, with the same name and the same content,\n" +
			"is not uploaded again. A different photo with the same name is uploaded\n" +
			"beside it.",
		RunE: kit.Run(nil, func(c *kit.Invocation) error {
			dc, err := photosContext(c)
			if err != nil {
				return err
			}
			src := c.Args[0]
			fi, err := os.Stat(src)
			if err != nil {
				return err
			}
			name := filepath.Base(src)
			plan, err := c.App.Drive.PlanPhotoUpload(c.Ctx, dc, name, func() (io.ReadCloser, error) {
				return os.Open(src)
			})
			if err != nil {
				return err
			}
			spec := ui.ResultSpec{
				Action: ui.Uploaded, Count: 1, Name: name,
				Detail: "to your photo library", Extra: map[string]any{"size": fi.Size()},
			}
			if plan.Duplicate != "" {
				spec.Count = 0
				spec.Detail = fmt.Sprintf("- %s is already in your photo library as %s",
					name, c.Mention(plan.Duplicate))
				spec.Extra["duplicate_of"] = plan.Duplicate
			}
			return kit.Mutate(c, spec, func() error {
				return c.App.Drive.PhotoUpload(c.Ctx, dc, plan, fi.ModTime().Unix(),
					drivesvc.UploadOptions{
						Label: "Uploading " + name, Progress: ui.NewProgress(c.UI()),
						TotalHint: fi.Size(), Modified: fi.ModTime(),
					})
			})
		}),
	}
}

func photosDownloadCmd() *cobra.Command {
	var dest kit.Destination
	var album string
	var all bool
	tag := photoTag("Download the photos with this tag")
	filtered := func() bool { return album != "" || tag.Set() || all }
	hint, scope := kit.HintList("album", "tag"), "every photo in the library"
	c := &cobra.Command{
		Use:   "download [REF...]",
		Short: "Download photos",
		Long: "Download photos.\n\n" +
			"Name the photos, or choose them with --album, --tag or --all. Each lands\n" +
			"under its own name with the modification time it has in Drive.",
		RunE: kit.Run([]kit.Step{kit.StepSelection(filtered, hint, scope), kit.StepExpand}, func(c *kit.Invocation) error {
			if _, err := tag.Value(); tag.Set() && err != nil {
				return err
			}
			dc, err := photosContext(c)
			if err != nil {
				return err
			}
			library := &kit.Lookup[drivesvc.Photo]{
				Kind: "photo",
				Load: func(ctx stdctx.Context) ([]drivesvc.Photo, error) {
					return c.App.Drive.PhotosList(ctx, dc, 0, false)
				},
				ID: func(p drivesvc.Photo) string { return p.LinkID },
			}
			selector := kit.Selector[drivesvc.Photo]{
				Noun: "photos", Columns: photoColumns(),
				IDOf:  func(p drivesvc.Photo) string { return p.LinkID },
				ByRef: library.Find, FilterHint: hint, Scope: scope,
			}
			if filtered() {
				selector.ByFilter = func(stdctx.Context) ([]drivesvc.Photo, error) {
					if all && album == "" && !tag.Set() {
						return library.Rows(c.Ctx)
					}
					return photosIn(c, dc, album, tag)
				}
			}
			sel, err := kit.Select(c, selector)
			if err != nil {
				return err
			}
			if err := dest.Validate(sel.Len() == 1); err != nil {
				return err
			}
			if dest.Stdout() {
				_, _, err := c.App.Drive.PhotoDownload(c.Ctx, dc, sel.IDs[0], c.UI().Out,
					drivesvc.DownloadOptions{Label: "Downloading"})
				return err
			}
			return kit.Mutate(c, ui.ResultSpec{
				Action: ui.Downloaded, Kind: "photos", Count: sel.Len(),
				Detail: "to " + dest.Describe(), Preview: sel.Preview(),
			}, func() error {
				for i, id := range sel.IDs {
					_, err := dest.StreamStamped(c, func(w io.Writer) (string, time.Time, error) {
						return c.App.Drive.PhotoDownload(c.Ctx, dc, id, w, drivesvc.DownloadOptions{
							Label: "Downloading", Progress: ui.Batch(ui.NewProgress(c.UI()), i+1, sel.Len()),
						})
					})
					if err != nil {
						return err
					}
				}
				return nil
			})
		}),
	}
	dest.Register(c)
	tag.Register(c)
	c.Flags().StringVar(&album, "album", "", "Download what is in this album, by name or ID")
	kit.All(c.Flags(), &all)
	return c
}

func photoTagVerb(use, short string, action ui.Action) *cobra.Command {
	return &cobra.Command{
		Use:   use + " REF...",
		Short: short,
		RunE: kit.Run([]kit.Step{kit.StepExpand}, func(c *kit.Invocation) error {
			dc, err := photosContext(c)
			if err != nil {
				return err
			}
			var copied int
			if err := kit.Mutate(c, ui.ResultSpec{
				Action: action, Kind: "photos", Count: len(c.Args), IDs: c.Args,
			}, func() error {
				if use == "favorite" {
					n, err := c.App.Drive.PhotosFavorite(c.Ctx, dc, c.Args)
					copied = n
					return err
				}
				return c.App.Drive.PhotosUnfavorite(c.Ctx, dc, c.Args)
			}); err != nil {
				return err
			}
			if copied > 0 {
				c.Note("%s had to be copied into your own timeline first.",
					ui.Quantity(copied, "photos"))
			}
			return nil
		}),
	}
}

func photosRemoveCmd(use, short string, action ui.Action, permanent bool) *cobra.Command {
	return &cobra.Command{
		Use:   use + " REF...",
		Short: short,
		RunE: kit.Run([]kit.Step{kit.StepExpand}, func(c *kit.Invocation) error {
			dc, err := photosContext(c)
			if err != nil {
				return err
			}
			sel, err := kit.SelectFrom(c, "photos", photoColumns(), &kit.Lookup[drivesvc.Photo]{
				Kind: "photo",
				Load: func(ctx stdctx.Context) ([]drivesvc.Photo, error) {
					return c.App.Drive.PhotosList(ctx, dc, 0, false)
				},
				ID: func(p drivesvc.Photo) string { return p.LinkID },
			})
			if err != nil {
				return err
			}
			detail := ""
			if !permanent {
				detail = "to trash"
			}
			return kit.Attempt(c, ui.ResultSpec{
				Action: action, Kind: "photos", Count: sel.Len(), IDs: sel.IDs, Detail: detail,
				Preview: sel.Preview(),
			}, func() ([]drivesvc.Refused, error) {
				return c.App.Drive.PhotosDelete(c.Ctx, dc, sel.IDs, permanent)
			})
		}),
	}
}

func albumsCmd() *cobra.Command {
	c := &cobra.Command{Use: "albums", Short: "Photo albums"}
	c.AddCommand(albumsListCmd(), albumsCreateCmd(), albumsDeleteCmd(), albumsUpdateCmd(),
		albumMembersCmd("add", "Put photos into an album", ui.Added, "into"),
		albumMembersCmd("remove", "Take photos out of an album", ui.Removed, "from"),
		shareCmd(albumsShared()))
	return c
}

func albumColumns() []ui.Column[drivesvc.Album] {
	return []ui.Column[drivesvc.Album]{
		{Header: "ID", ID: true, Cell: func(a drivesvc.Album) string { return a.LinkID }},
		{Header: "NAME", Flex: true, Handle: true, Cell: func(a drivesvc.Album) string { return a.Name }},
		{Header: "PHOTOS", Right: true, Cell: func(a drivesvc.Album) string {
			return strconv.Itoa(a.PhotoCount)
		}},
	}
}

func albumsUpdateCmd() *cobra.Command {
	var cover, name string
	c := &cobra.Command{
		Use:   "update REF",
		Short: "Rename an album, or change its cover",
		Long: "Rename an album, or change its cover.\n\n" +
			"A cover has to be a photo the album holds. Anything you do not mention is\n" +
			"left alone.",
		RunE: kit.Run([]kit.Step{kit.StepExpand, func(*kit.Invocation) error {
			if cover == "" && name == "" {
				return kit.Fail("Nothing to change.").Hint("pass --name or --cover.")
			}
			return nil
		}}, func(c *kit.Invocation) error {
			dc, err := photosContext(c)
			if err != nil {
				return err
			}
			album, err := albumList(c, dc).Find(c.Ctx, c.Args[0])
			if err != nil {
				return err
			}
			photoID := ""
			if cover != "" {
				if photoID, err = kit.Expand(c.App, cover); err != nil {
					return err
				}
			}
			shown := album.Name
			if name != "" {
				shown = name
			}
			return kit.Mutate(c, ui.ResultSpec{
				Action: ui.Updated, Kind: "albums", Count: 1, Name: shown,
				IDs: []string{album.LinkID},
			}, func() error {
				if name != "" {
					if err := c.App.Drive.AlbumRename(c.Ctx, dc, album, name); err != nil {
						return err
					}
				}
				if photoID == "" {
					return nil
				}
				return c.App.Drive.AlbumSetCover(c.Ctx, dc, album.LinkID, photoID)
			})
		}),
	}
	c.Flags().StringVar(&name, "name", "", "New name for the album")
	c.Flags().StringVar(&cover, "cover", "", "Which of the album's photos represents it")
	return c
}

func albumList(c *kit.Invocation, dc *drivesvc.Context) *kit.Lookup[drivesvc.Album] {
	return &kit.Lookup[drivesvc.Album]{
		Kind: "album",
		Load: func(ctx stdctx.Context) ([]drivesvc.Album, error) {
			return c.App.Drive.AlbumsList(ctx, dc)
		},
		ID:     func(a drivesvc.Album) string { return a.LinkID },
		Handle: func(a drivesvc.Album) string { return a.Name },
	}
}

func albumsListCmd() *cobra.Command {
	var held kit.Held[drivesvc.Album]
	c := &cobra.Command{
		Use:   "list",
		Short: "List albums",
		RunE: kit.Run(nil, func(c *kit.Invocation) error {
			dc, err := photosContext(c)
			if err != nil {
				return err
			}
			albums, err := albumList(c, dc).Rows(c.Ctx)
			if err != nil {
				return err
			}
			return held.Answer(c, ui.TableSpec[drivesvc.Album]{
				Noun: "albums", Columns: albumColumns(),
			}, albums)
		}),
	}
	held.Register(c, "albums",
		kit.Key[drivesvc.Album]{Name: "name", Less: func(a, b drivesvc.Album) int { return kit.Fold(a.Name, b.Name) }},
		kit.Key[drivesvc.Album]{Name: "photos", Less: func(a, b drivesvc.Album) int { return kit.Ints(int64(a.PhotoCount), int64(b.PhotoCount)) }},
	)
	return c
}

func albumsCreateCmd() *cobra.Command {
	var name string
	c := &cobra.Command{
		Use:   "create",
		Short: "Create an album",
		RunE: kit.Run(nil, func(c *kit.Invocation) error {
			dc, err := photosContext(c)
			if err != nil {
				return err
			}
			return kit.Create(c, ui.ResultSpec{
				Action: ui.Created, Kind: "albums", Name: name,
			}, func() (string, error) { return c.App.Drive.AlbumCreate(c.Ctx, dc, name) })
		}),
	}
	c.Flags().StringVar(&name, "name", "", "Name for the new album")
	_ = c.MarkFlagRequired("name")
	return c
}

func albumsDeleteCmd() *cobra.Command {
	var withPhotos bool
	c := &cobra.Command{
		Use:   "delete REF...",
		Short: "Delete albums",
		RunE: kit.Run([]kit.Step{kit.StepExpand}, func(c *kit.Invocation) error {
			dc, err := photosContext(c)
			if err != nil {
				return err
			}
			sel, err := kit.SelectFrom(c, "albums", albumColumns(), albumList(c, dc))
			if err != nil {
				return err
			}
			detail := "keeping their photos"
			if withPhotos {
				detail = "and trashing their photos"
			}
			return kit.Mutate(c, ui.ResultSpec{
				Action: ui.Deleted, Kind: "albums", Count: sel.Len(), IDs: sel.IDs, Detail: detail,
				Name:    kit.Sole(sel.Rows, func(a drivesvc.Album) string { return a.Name }),
				Preview: sel.Preview(),
			}, func() error {
				for _, id := range sel.IDs {
					if err := c.App.Drive.AlbumDelete(c.Ctx, dc, id, withPhotos); err != nil {
						return err
					}
				}
				return nil
			})
		}),
	}
	c.Flags().BoolVar(&withPhotos, "delete-photos", false, "Also move the album's photos to the trash")
	return c
}

func albumMembersCmd(use, short string, action ui.Action, preposition string) *cobra.Command {
	return &cobra.Command{
		Use:   use + " REF PHOTO_REF...",
		Short: short,
		RunE: kit.Run([]kit.Step{kit.StepExpand}, func(c *kit.Invocation) error {
			dc, err := photosContext(c)
			if err != nil {
				return err
			}
			album, photos := c.Args[0], kit.Dedupe(c.Args[1:])
			return kit.Mutate(c, ui.ResultSpec{
				Action: action, Kind: "photos", Count: len(photos), IDs: photos,
				Detail: preposition + " the album",
			}, func() error {
				if use == "add" {
					return c.App.Drive.AlbumAddPhotos(c.Ctx, dc, album, photos)
				}
				return c.App.Drive.AlbumRemovePhotos(c.Ctx, dc, album, photos)
			})
		}),
	}
}
