package cli

import (
	"cmp"
	"context"
	"io"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
	"github.com/eyadsibai/rimokon/core/internal/shared/pair"
)

// followApp links to what plays on the TV that the media keys are for, as the settings have it now, for a call on
// this computer. There's no link (nil) to a TV that never says what its apps do, and none to one that's away from
// home: whoever watches there isn't on the call. Nobody asked for this: the TV isn't woken, and it
// isn't made to ask whether it may be paired.
func (b *rimokon) followApp(ctx context.Context) (device.AppLink, error) {
	s, err := config.Settings()
	if err != nil {
		return nil, err
	}
	tv, err := config.ResolveTV(b.wantTV, s)
	if err != nil {
		return nil, err
	}
	if remoteTV(tv) {
		return nil, nil
	}
	cfg := device.Config{}
	if tv != nil {
		exportRoute(tv)
		cfg = tvConfig(tv.Value("name"), tv)
	}
	cfg.Kind = cmp.Or(cfg.Kind, config.DefaultKind) // with no TV set up, an LG is looked for
	drv, err := device.Open(cfg)
	if err != nil {
		return nil, err
	}
	f, ok := drv.(device.AppFollower)
	if !ok {
		return nil, nil
	}
	if p, ok := drv.(device.Prompter); ok {
		p.PromptTo(io.Discard)
	}
	return f.FollowApp(pair.ByItself(ctx))
}
