package dlna

import (
	"context"
	"time"
)

// SaysCurrentURI and SaysTrackURI are the two answers in which a TV names what's on it.
const (
	SaysCurrentURI = "CurrentURI" // to GetMediaInfo
	SaysTrackURI   = "TrackURI"   // to GetPositionInfo
)

// Says is what the TV has in one of those: uri is as it gives it ("" when it's empty). Without one, why
// says so. MediaURI makes one answer of the two.
func (p *Player) Says(ctx context.Context, field string) (uri, why string) {
	action := "GetMediaInfo"
	if field == SaysTrackURI {
		action = "GetPositionInfo"
	}
	reply, err := soap(ctx, p.ctrl, AVT, action, []arg{{"InstanceID", "0"}}, 5*time.Second)
	if err != nil {
		return "", "no answer (" + Why(err) + ")"
	}
	uri, found, valid := mediaURI(reply, field)
	switch {
	case !valid:
		return "", "an answer that can't be read"
	case !found:
		return "", "an answer without " + field
	}
	return uri, ""
}
