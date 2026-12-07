package podman

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
)

var ErrRegistryBlocked = errors.New("the image registry is not reachable from this runner")

func registryHost(image string) string {
	host, _, _ := strings.Cut(image, "/")
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return strings.Trim(host, "[]")
}

func (d *Driver) checkRegistry(ctx context.Context, image string) error {
	host := registryHost(image)
	if _, err := d.guard.Resolve(ctx, host); err != nil {
		return fmt.Errorf("%w: %s: %w", ErrRegistryBlocked, host, err)
	}
	return nil
}
