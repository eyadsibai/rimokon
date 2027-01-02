package dlna

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"
)

const connectionManager = "urn:schemas-upnp-org:service:ConnectionManager:1"

var sinkRE = regexp.MustCompile(`(?s)<Sink(?:\s[^>]*)?>(.*?)</Sink>`)

// Plays are the types of media that the TV says it plays over HTTP, in small letters and without their
// parameters: "audio/flac", or "*" for any. nil when it doesn't say.
func (p *Player) Plays(ctx context.Context) []string {
	if p.manager == "" {
		return nil
	}
	xml, err := soap(ctx, p.manager, connectionManager, "GetProtocolInfo", nil, 3*time.Second)
	if err != nil {
		return nil
	}
	var types []string
	if m := sinkRE.FindStringSubmatch(xml); m != nil {
		for one := range strings.SplitSeq(m[1], ",") {
			f := strings.SplitN(strings.TrimSpace(one), ":", 4) // protocol, network, type, and the rest
			if len(f) < 3 || f[0] != "http-get" && f[0] != "*" {
				continue
			}
			kind, _, _ := strings.Cut(strings.ToLower(f[2]), ";")
			if kind = strings.TrimSpace(kind); kind != "" && !slices.Contains(types, kind) {
				types = append(types, kind)
			}
		}
	}
	return types
}
