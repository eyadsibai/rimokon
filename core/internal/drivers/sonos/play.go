package sonos

import (
	"context"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/lazy"
)

// Playing an address (#139), for the room that leads a group and all that play along with it.
//
// https://sonos.svrooij.io/services/av-transport.html has the actions, and what a room that follows another one says to
// them. https://github.com/SoCo/SoCo/blob/master/soco/core.py (play_uri) has what goes with an address: a track is a
// music track, with its type and its title. What has no end is a radio station. Sonos refuses one at an http://
// address, and takes it at x-rincon-mp3radio://.

const (
	radioScheme = "x-rincon-mp3radio://"
	follows     = "x-rincon:" // and the uid of the room that leads
)

// formats is from https://docs.sonos.com/docs/supported-audio-formats, which has no more than two channels in it.
var formats = device.SpeakerFormats{Rate: 48000, Channels: 2,
	Types: []string{"audio/mpeg", "audio/mp4", "audio/aac", "audio/flac", "application/ogg", "audio/wma", "audio/x-ms-wma"}}

// tell has this room, which leads its group, do something.
func (s *Speaker) tell(ctx context.Context, action string, args ...arg) error {
	_, err := s.call(ctx, avTransport, action, append([]arg{{"InstanceID", "0"}}, args...))
	return transportError(err)
}

func (s *Speaker) Play(ctx context.Context) error  { return s.tell(ctx, "Play", arg{"Speed", "1"}) }
func (s *Speaker) Pause(ctx context.Context) error { return s.tell(ctx, "Pause") }
func (s *Speaker) Stop(ctx context.Context) error  { return s.tell(ctx, "Stop") }

func (s *Speaker) Seek(ctx context.Context, to time.Duration) error {
	at := int(to / time.Second)
	return s.tell(ctx, "Seek", arg{"Unit", "REL_TIME"}, arg{"Target", fmt.Sprintf("%d:%02d:%02d", at/3600, at/60%60, at%60)})
}

func (s *Speaker) Hand(ctx context.Context, sound device.Sound) error {
	address := sound.URL
	if sound.Live {
		where, ok := strings.CutPrefix(address, "http://")
		if !ok {
			return device.Errorf(device.ErrCantDo, "a Sonos plays a live stream only from an http:// address")
		}
		address = radioScheme + where
	}
	return s.tell(ctx, "SetAVTransportURI", arg{"CurrentURI", address}, arg{"CurrentURIMetaData", metadata(address, sound)})
}

// metadata is what goes with an address: its title, which the Sonos app shows, and how long it is.
func metadata(address string, sound device.Sound) string {
	var b strings.Builder
	b.WriteString(`<DIDL-Lite xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/" ` +
		`xmlns:r="urn:schemas-rinconnetworks-com:metadata-1-0/" xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/">`)
	title := "<dc:title>" + escaped(Printable(sound.Title)) + "</dc:title>"
	if sound.Live {
		b.WriteString(`<item id="R:0/0/0" parentID="R:0/0" restricted="true">` + title +
			`<upnp:class>object.item.audioItem.audioBroadcast</upnp:class>` +
			`<desc id="cdudn" nameSpace="urn:schemas-rinconnetworks-com:metadata-1-0/">SA_RINCON65031_</desc>`)
	} else {
		lasts := ""
		if at := int(sound.Length / time.Second); at > 0 {
			lasts = fmt.Sprintf(` duration="%d:%02d:%02d"`, at/3600, at/60%60, at%60)
		}
		b.WriteString(`<item id="1" parentID="0" restricted="true"><res protocolInfo="http-get:*:` + escaped(sound.MIME) + `:*"` + lasts + `>` +
			escaped(address) + `</res>` + title + `<upnp:class>object.item.audioItem.musicTrack</upnp:class>`)
	}
	return b.String() + "</item></DIDL-Lite>"
}

func escaped(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s)) // a strings.Builder takes everything
	return b.String()
}

func (s *Speaker) Playing(ctx context.Context) (p device.SpeakerPlaying, err error) {
	var place map[string]string
	var placeErr error
	var asked sync.WaitGroup
	asked.Add(1)
	go func() {
		defer asked.Done()
		place, placeErr = s.fields(ctx, avTransport, "GetPositionInfo", []arg{{"InstanceID", "0"}}, "TrackURI")
	}()
	p.State, err = s.transportState(ctx)
	asked.Wait()
	if err == nil {
		err = placeErr
	}
	if err != nil {
		return device.SpeakerPlaying{}, transportError(err)
	}
	p.State, p.Address = Printable(p.State), place["TrackURI"]
	p.At, p.Length = span(place["RelTime"]), span(place["TrackDuration"])
	if p.Length == 0 { // a station's
		p.Length = -1
	}
	p.Follows = strings.HasPrefix(p.Address, follows)
	return p, nil
}

func (s *Speaker) Given(ctx context.Context) (string, error) {
	media, err := s.fields(ctx, avTransport, "GetMediaInfo", []arg{{"InstanceID", "0"}}, "CurrentURI")
	return media["CurrentURI"], transportError(err)
}

var spans = lazy.Pattern(`^([0-9]{1,4}):([0-9]{2}):([0-9]{2})(?:\.[0-9]+)?$`)

// span is the time in "1:02:03", and less than 0 for anything else ("NOT_IMPLEMENTED").
func span(text string) time.Duration {
	m := spans.FindStringSubmatch(text)
	if m == nil {
		return -1
	}
	at := 0
	for _, part := range m[1:] {
		n, _ := strconv.Atoi(part) // digits, and few enough
		at = at*60 + n
	}
	return time.Duration(at) * time.Second
}

// System lists the rooms: not the speakers that have none of their own, as the second one of a stereo pair.
func (s *Speaker) System(ctx context.Context, speakers []device.Speaker) (system device.SpeakerSystem, err error) {
	groups, err := s.topology(ctx)
	if err != nil {
		return system, transportError(err)
	}
	for _, group := range groups {
		var rooms []device.Room
		for _, member := range visible(group.Members) {
			room := device.Room{ID: member.UID, Name: Printable(member.Name)}
			if at, err := s.coordinatorAt(member.Location); err == nil {
				at.info.Name = room.Name
				room.Speaker = at
			}
			if rooms = append(rooms, room); member.UID == group.Coordinator { // it goes first
				last := len(rooms) - 1
				rooms[0], rooms[last] = rooms[last], rooms[0]
			}
		}
		if len(rooms) > 0 {
			system.Groups = append(system.Groups, rooms)
		}
	}
	system.Places = make([]device.RoomPlace, len(speakers))
	var asked sync.WaitGroup
	asked.Add(len(speakers))
	for i, o := range speakers {
		go func() {
			defer asked.Done()
			at := o.(*Speaker).among(ctx, groups)
			if at.group != nil {
				system.Places[i] = device.RoomPlace{ID: at.uid, Part: at.part}
			}
		}()
	}
	asked.Wait()
	return system, nil
}
