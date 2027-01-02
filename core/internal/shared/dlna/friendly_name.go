package dlna

import (
	"context"
	"errors"
	"html"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/py"
	"github.com/eyadsibai/rimokon/core/internal/shared/demomode"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
)

// FriendlyName is what the device at host calls itself, as it says it: "[LG] webOS TV OLED55C1PVA". st is a
// service or a kind of device that it answers a search for.
func FriendlyName(ctx context.Context, host, st string) (string, error) {
	if demomode.Active() != nil {
		return "", demomode.ErrOutside
	}
	port, err := Port()
	if err != nil {
		return "", err
	}
	loc, err := searchDescription(ctx, host, st, port, hostAddresses(ctx, host))
	if err != nil {
		return "", err
	}
	data, err := fetch(ctx, "GET", loc, nil, nil, 5*time.Second, replyLimit)
	if err != nil {
		return "", err
	}
	for _, name := range between(py.DecodeIgnore(data), "<friendlyName>", "</friendlyName>", true, false) {
		if name = strings.TrimSpace(textfmt.Printable(html.UnescapeString(name))); name != "" {
			return name, nil
		}
	}
	return "", errors.New("the TV's description has no name")
}
