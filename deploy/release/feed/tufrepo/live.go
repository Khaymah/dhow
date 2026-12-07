package tufrepo

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

const DefaultLiveURL = "https://khaymah.github.io/dhow/updates/"

func LiveSource(base string) (updatefeed.Source, error) {
	return updatefeed.NewHTTPSource(base, updatefeed.MetadataClient(updatefeed.NetworkOptions{}), false)
}

func CheckLive(ctx context.Context, source updatefeed.Source, meta string, root []byte, now time.Time) (*Issue, error) {
	branch, err := Verify(ctx, DirSource{Dir: meta}, root, now)
	if err != nil {
		return nil, fmt.Errorf("the metadata on the branch does not verify: %w", err)
	}
	client, err := updatefeed.New(updatefeed.Options{Root: root, Metadata: source, Now: func() time.Time { return now }})
	if err != nil {
		return nil, err
	}
	live, err := client.Refresh(ctx, updatefeed.State{})
	if err != nil {
		return liveIssue(fmt.Sprintf("the metadata on the live site does not verify: %v", err), now), nil
	}
	l, b := live.State, branch.State
	if l.TimestampVersion != b.TimestampVersion || l.SnapshotVersion != b.SnapshotVersion || l.TargetsVersion != b.TargetsVersion {
		text := fmt.Sprintf("the live site serves timestamp %d, snapshot %d and targets %d, and the branch has timestamp %d, snapshot %d and targets %d",
			l.TimestampVersion, l.SnapshotVersion, l.TargetsVersion, b.TimestampVersion, b.SnapshotVersion, b.TargetsVersion)
		return liveIssue(text, now), nil
	}
	return nil, nil
}

func liveIssue(problem string, now time.Time) *Issue {
	body := "The update feed that clients download is not the one on the tuf-metadata branch:\n\n- " + problem +
		"\n\nA Pages deployment may have failed or served an older copy. Run the Update feed workflow again and check the github-pages environment.\n" +
		fmt.Sprintf("\nChecked at %s.\n", now.UTC().Format(time.RFC3339))
	return &Issue{Title: "The live update feed does not match the branch", Body: body}
}

func CheckBase(ctx context.Context, source updatefeed.Source, previous, root []byte, now time.Time) error {
	live, err := Verify(ctx, source, root, now)
	var status *updatefeed.StatusError
	if errors.Is(err, updatefeed.ErrNotFound) || (errors.As(err, &status) && status.Status == http.StatusNotFound) {
		if len(previous) != 0 {
			return fmt.Errorf("%w: nothing is published yet but the base has targets", ErrAppendOnly)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("the published feed could not be checked: %w", err)
	}
	if len(previous) == 0 {
		return fmt.Errorf("%w: the base is empty but a feed is published", ErrAppendOnly)
	}
	base, err := parseTargets(previous)
	if err != nil {
		return err
	}
	if base.Signed.Version < live.State.TargetsVersion {
		return fmt.Errorf("%w: the base is targets %d and the published feed has %d", ErrAppendOnly, base.Signed.Version, live.State.TargetsVersion)
	}
	for path, target := range live.Targets {
		file, ok := base.Signed.Targets[path]
		if !ok || hex.EncodeToString(file.Hashes[sha256Name]) != target.Sha256 {
			return fmt.Errorf("%w: %s of the published feed is missing from the base or differs", ErrAppendOnly, path)
		}
	}
	return nil
}
