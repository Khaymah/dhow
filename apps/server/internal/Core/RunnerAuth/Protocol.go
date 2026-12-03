package runnerauth

import (
	"context"
	"net/http"
	"strconv"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
	middleware "github.com/Khaymah/dhow/apps/server/internal/Core/Middleware"
)

type ProtocolRefusal struct {
	Min      int
	Current  int
	Selected int
}

func (r ProtocolRefusal) setHeaders(h http.Header) {
	h.Set(config.RunnerProtocolMinHeader, strconv.Itoa(r.Min))
	h.Set(config.RunnerProtocolCurrentHeader, strconv.Itoa(r.Current))
	if r.Selected > 0 {
		h.Set(config.RunnerProtocolSelectedHeader, strconv.Itoa(r.Selected))
	}
}

func parseProtocol(raw string) (int, bool) {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || strconv.Itoa(n) != raw {
		return 0, false
	}
	return n, true
}

func (g *Gate) minProtocol() int {
	return max(1, g.protocol-config.RunnerProtocolWindow)
}

func (g *Gate) checkProtocol(ctx context.Context, header http.Header) (ProtocolRefusal, bool) {
	lowest := g.minProtocol()
	p, ok := parseProtocol(header.Get(config.RunnerProtocolHeader))
	if ok && len(header.Values(config.RunnerProtocolHeader)) == 1 && p >= lowest && p <= g.protocol {
		if p < g.protocol {
			g.log.InfoContext(ctx, "runner accepted at an older protocol",
				"request_id", middleware.RequestIDFrom(ctx), "protocol", p, "current", g.protocol)
		}
		return ProtocolRefusal{}, true
	}
	refusal := ProtocolRefusal{Min: lowest, Current: g.protocol}
	if highest, ok := parseProtocol(header.Get(config.RunnerProtocolMaxHeader)); ok {
		if selected := min(highest, g.protocol); selected >= lowest {
			refusal.Selected = selected
		}
	}
	return refusal, false
}
