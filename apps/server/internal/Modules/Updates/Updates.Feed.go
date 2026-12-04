package updates

import (
	"fmt"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	"github.com/Khaymah/dhow/internal/netguard"
	"github.com/Khaymah/dhow/internal/updatefeed"
)

type FeedOptions struct {
	Network config.Updates
	Dev     bool
	Lookup  netguard.Lookup
	Dial    netguard.DialFunc
}

func NewFeed(o FeedOptions) (*updatefeed.Client, error) {
	network := updatefeed.NetworkOptions{
		Allowed: o.Network.AllowedRanges(), AllowHTTP: o.Dev && o.Network.Mirror() && o.Network.URL.Scheme == "http",
		Lookup: o.Lookup, Dial: o.Dial, Proxy: o.Network.Proxy,
	}
	metadataBase, targetsBase := updatefeed.DefaultMetadataURL, updatefeed.DefaultTargetsURL
	targetsClient := updatefeed.TargetsClient(network)
	if o.Network.Mirror() {
		metadataBase = o.Network.URL.String()
		targetsBase = metadataBase
		targetsClient = updatefeed.MetadataClient(network)
	}
	metadata, err := updatefeed.NewHTTPSource(metadataBase, updatefeed.MetadataClient(network), network.AllowHTTP)
	if err != nil {
		return nil, fmt.Errorf("build the update feed metadata source: %w", err)
	}
	targets, err := updatefeed.NewHTTPSource(targetsBase, targetsClient, network.AllowHTTP)
	if err != nil {
		return nil, fmt.Errorf("build the update feed release source: %w", err)
	}
	return updatefeed.New(updatefeed.Options{Metadata: metadata, Targets: targets})
}
