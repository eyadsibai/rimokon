//go:build linux || darwin

package lg

import (
	"net/url"

	"github.com/eyadsibai/rimokon/core/internal/sim/simkit"
)

// ----- Another app over its player's video (#824) -----
//
// What a real LG's player answers then isn't known. Known is only this, of one on 2027-01-02: after a stop, with the
// app from before on screen again, it said STOPPED, and still named the address of the video it had last.

// Behind is what its player answers, and does, once another app is on screen over its video.
type Behind struct {
	State string                  // what it says: "STOPPED", "PLAYING", ...
	Names func(uri string) string // the address it names, of the one it was given (nil: that one)
	// StopsApp has a Stop, which is meant for the player's video, close the app on screen.
	StopsApp bool
}

// BehindAnApp has an app that comes on screen over its player's video end that. The player then answers as b has it,
// until it's given another video. Without this, the video plays on behind the app.
func (s *Sim) BehindAnApp(b Behind) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.behind = &b
}

// cover is for an app that has come on screen (s.mu held).
func (s *Sim) cover() {
	if state := s.player.State().State; s.behind != nil && (state == "PLAYING" || state == "PAUSED_PLAYBACK") {
		s.player.Do("Stop", "")
		s.covered = true
	}
}

// behindApp is its player's reply to action with another app over the video (s.mu held).
func (s *Sim) behindApp(action, reply string) string {
	switch {
	case action == "GetTransportInfo":
		return simkit.Response(simkit.AVTransport, action, "<CurrentTransportState>"+s.behind.State+"</CurrentTransportState>"+
			"<CurrentTransportStatus>OK</CurrentTransportStatus><CurrentSpeed>1</CurrentSpeed>")
	case (action == "GetMediaInfo" || action == "GetPositionInfo") && s.behind.Names != nil:
		return simkit.NameOther(reply, s.behind.Names)
	case action == "Stop" && s.behind.StopsApp:
		s.foreground(homeApp)
	}
	return reply
}

// Walled has its player reach no video at this port: a computer's firewall lets TVs in only where the person has
// opened it. The player then stops.
func (s *Sim) Walled(port string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.walled = port
}

// behindWall says whether a firewall keeps the TV from link, and then stops its player.
func (s *Sim) behindWall(link string) bool {
	s.mu.Lock()
	port := s.walled
	s.mu.Unlock()
	u, err := url.Parse(link)
	if port == "" || err != nil || u.Port() != port {
		return false
	}
	s.player.Ends(0)
	return true
}
