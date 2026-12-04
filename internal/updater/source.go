package updater

import (
	"context"
	"fmt"

	"github.com/Khaymah/dhow/internal/updatefeed"
)

type FeedClient interface {
	Refresh(ctx context.Context, state updatefeed.State) (updatefeed.Result, error)
	Release(ctx context.Context, version string, targets map[string]updatefeed.Target) (updatefeed.Release, error)
}

type FeedSource struct {
	Client  FeedClient
	Targets updatefeed.Source
	Store   Store
}

func (s FeedSource) Release(ctx context.Context, version string) (updatefeed.Release, error) {
	state, _, err := s.Store.ReadFeed()
	if err != nil {
		return updatefeed.Release{}, fmt.Errorf("read the stored feed state: %w", err)
	}
	state.ETag = ""
	result, err := s.Client.Refresh(ctx, state)
	if err != nil {
		return updatefeed.Release{}, err
	}
	if err := s.Store.WriteFeed(result.State); err != nil {
		return updatefeed.Release{}, fmt.Errorf("store the feed state: %w", err)
	}
	if _, ok := result.Targets[releasePath(version)]; !ok {
		return updatefeed.Release{}, fmt.Errorf("%w: %s", ErrNotInFeed, version)
	}
	return s.Client.Release(ctx, version, result.Targets)
}

func (s FeedSource) Archive(ctx context.Context, rel updatefeed.Release, artifact updatefeed.Artifact) ([]byte, error) {
	doc, err := s.Targets.Fetch(ctx, fmt.Sprintf("v%s/%s", rel.Version, artifact.Name), artifact.Size, "")
	if err != nil {
		return nil, err
	}
	if int64(len(doc.Body)) != artifact.Size || hashBytes(doc.Body) != artifact.Sha256 {
		return nil, fmt.Errorf("%w: the archive %s does not match the signed length and hash", updatefeed.ErrSignatureInvalid, artifact.Name)
	}
	return doc.Body, nil
}

func releasePath(version string) string {
	return fmt.Sprintf("v%s/%s", version, updatefeed.ReleaseTargetName)
}
