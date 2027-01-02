package roku

import (
	"cmp"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/apps"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
	"github.com/eyadsibai/rimokon/core/internal/shared/shows"
	"github.com/eyadsibai/rimokon/core/internal/shared/textfmt"
	"github.com/eyadsibai/rimokon/core/internal/shared/youtube"
)

type listedApp struct {
	ID   string `xml:"id,attr"`
	Type string `xml:"type,attr"`
	Name string `xml:",chardata"`
}

var channelID = lazy.Pattern(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

func (s *session) listed(ctx context.Context) ([]listedApp, error) {
	var result struct {
		XMLName xml.Name    `xml:"apps"`
		Apps    []listedApp `xml:"app"`
	}
	err := s.request(ctx, http.MethodGet, "/query/apps", nil, &result)
	return result.Apps, err
}
func (s *session) Apps(ctx context.Context) ([]device.App, error) {
	list, err := s.listed(ctx)
	if err != nil {
		return nil, err
	}
	out := []device.App{}
	for _, a := range list {
		if a.Type != "tvin" && !strings.HasPrefix(a.ID, "tvinput.") && channelID.MatchString(a.ID) {
			out = append(out, device.App{ID: a.ID, Name: textfmt.Printable(a.Name)})
		}
	}
	return out, nil
}
func (s *session) Resolve(ctx context.Context, words []string) (device.App, error) {
	list, err := s.Apps(ctx)
	if err != nil {
		return device.App{}, err
	}
	q := strings.ToLower(strings.TrimSpace(strings.Join(words, " ")))
	for _, a := range list {
		if strings.ToLower(a.Name) == q {
			return a, nil
		}
	}
	known := apps.Find(q)
	if known != nil {
		if i := slices.IndexFunc(list, func(a device.App) bool { return channelOf(known, a) }); i >= 0 {
			return list[i], nil
		}
	}
	var prefixes []device.App
	for _, a := range list {
		if q != "" && strings.HasPrefix(strings.ToLower(a.Name), q) {
			prefixes = append(prefixes, a)
		}
	}
	if len(prefixes) == 1 {
		return prefixes[0], nil
	}
	for _, a := range list {
		if strings.EqualFold(a.ID, q) {
			return a, nil
		}
	}
	if len(prefixes) > 1 {
		return device.App{}, device.Errorf(device.ErrCantDo, "several Roku apps match; give the full name or ID")
	}
	if known != nil && known.Roku != "" {
		return device.App{}, doesntHave(known.Label)
	}
	return device.App{}, device.Errorf(device.ErrCantDo, "no app matching the requested name or ID; see: rimokon tv apps")
}

// channelOf says whether the Roku's channel a is this app. It can have another name there: Disney+ is
// "Disney Plus". An app whose channel ID isn't known goes by its own other names.
func channelOf(known *apps.App, a device.App) bool {
	if known.Roku != "" {
		return a.ID == known.Roku
	}
	return slices.ContainsFunc(known.Names(), func(name string) bool { return apps.Norm(name) == apps.Norm(a.Name) })
}

func doesntHave(app string) error {
	return device.Errorf(device.ErrCantDo, "the TV doesn't have "+app)
}

func (s *session) launch(ctx context.Context, app device.App, query url.Values) error {
	if !channelID.MatchString(app.ID) || strings.HasPrefix(app.ID, "tvinput.") {
		return device.Errorf(device.ErrCantDo, "invalid Roku channel ID")
	}
	if _, err := s.currentReceiver(ctx); err != nil {
		return err
	}
	err := s.request(ctx, http.MethodPost, "/launch/"+url.PathEscape(app.ID), query, nil)
	if errors.Is(err, errNotThere) {
		return doesntHave(cmp.Or(app.Name, app.ID))
	}
	return err
}
func (s *session) Launch(ctx context.Context, app device.App, params device.Params) error {
	if len(params) > 0 {
		return device.Unsupported("open an app with --params")
	}
	return s.launch(ctx, app, nil)
}
func (s *session) NoLaunchParams()                        {}
func (s *session) Quit(context.Context, device.App) error { return device.Unsupported("close apps") }
func (s *session) Foreground(ctx context.Context) (device.App, error) {
	var result struct {
		XMLName xml.Name   `xml:"active-app"`
		App     *listedApp `xml:"app"`
	}
	if err := s.request(ctx, http.MethodGet, "/query/active-app", nil, &result); err != nil {
		return device.App{}, err
	}
	if result.App == nil {
		return device.App{}, device.Errorf(device.ErrBadReply, "the Roku didn't identify its current app")
	}
	a := result.App
	if a.ID != "" && !channelID.MatchString(a.ID) {
		return device.App{}, device.Errorf(device.ErrBadReply, "the Roku sent an invalid app ID")
	}
	return device.App{ID: a.ID, Name: textfmt.Printable(a.Name)}, nil
}
func (d *Driver) PlayYouTube(ctx context.Context, link string, _ func(string)) error {
	video, err := youtube.ParseID(link)
	if err != nil {
		return device.Errorf(device.ErrCantDo, "not a YouTube video link or ID")
	}
	opened, err := d.Connect(ctx, device.PairNever)
	if err != nil {
		return err
	}
	defer opened.Close()
	return opened.(*session).launch(ctx, device.App{ID: "837", Name: "YouTube"}, url.Values{"contentId": {video}, "mediaType": {"live"}})
}

var inputByApp = map[string]device.Input{
	"tvinput.dtv":   {ID: "tuner", Label: "Live TV", Connected: true},
	"tvinput.cvbs":  {ID: "av", Label: "AV", Connected: true},
	"tvinput.hdmi1": {ID: "HDMI_1", Label: "HDMI 1", Connected: true},
	"tvinput.hdmi2": {ID: "HDMI_2", Label: "HDMI 2", Connected: true},
	"tvinput.hdmi3": {ID: "HDMI_3", Label: "HDMI 3", Connected: true},
	"tvinput.hdmi4": {ID: "HDMI_4", Label: "HDMI 4", Connected: true},
}

func (s *session) Inputs(ctx context.Context) ([]device.Input, error) {
	if !s.info.IsTV() {
		return nil, device.Unsupported("list its inputs")
	}
	list, err := s.listed(ctx)
	if err != nil {
		return nil, err
	}
	out := []device.Input{}
	for _, a := range list {
		if a.Type == "tvin" {
			if in, ok := inputByApp[a.ID]; ok {
				out = append(out, in)
			}
		}
	}
	return out, nil
}
func (s *session) SetInput(ctx context.Context, input device.Input) error {
	if !s.info.IsTV() {
		return device.Unsupported("switch inputs")
	}
	var key string
	switch input.ID {
	case "tuner":
		key = "InputTuner"
	case "av":
		key = "InputAV1"
	case "HDMI_1", "HDMI_2", "HDMI_3", "HDMI_4":
		key = "InputHDMI" + strings.TrimPrefix(input.ID, "HDMI_")
	default:
		return device.Errorf(device.ErrCantDo, fmt.Sprintf("no such Roku input %q", input.ID))
	}
	return s.press(ctx, "keypress", key)
}

func canLinkTitle(t shows.Title) bool {
	kind, _ := t.Parts()
	return t.Service == "Netflix" && kind != "" || t.Service == "Disney+" && kind == "movie"
}

// Roku needs both the public item ID and its kind. The latter comes
// from the owner, never a guess from a title or the last TV used.
func (s *session) OpenShow(ctx context.Context, t shows.Title) error {
	if !t.Valid() || !canLinkTitle(t) {
		return device.Unsupported("open that title")
	}
	kind, id := t.Parts()
	app := device.App{ID: apps.Find(t.Service).Roku, Name: t.Service}
	return s.launch(ctx, app, url.Values{"contentId": {id}, "mediaType": {kind}})
}
