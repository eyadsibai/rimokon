package caster

import (
	"testing"
	"time"
)

func TestBroadcastLoadForgetsThePreviousClock(t *testing.T) {
	m, _, now := playing("dlna")
	m.pos.flow.until, m.heard.wentOn = now.Add(flowGap), *now
	m.starting()
	if m.pos.flow != (flowClock{}) || !m.heard.wentOn.IsZero() {
		t.Fatal("the new video inherited reads or clock movement from the last one")
	}
}

func TestBroadcastUsesOnlyTheCurrentClock(t *testing.T) {
	m, screen, now := playing("dlna")
	m.pos.flow.until = now.Add(flowGap)
	m.pos.stand = *now
	m.pos.stopsCounting()
	if !m.pos.stand.IsZero() {
		t.Error("the count from the start survived a stop")
	}
	m.heeds(reply{now: *now, looked: screen.say, at: 501, known: true}, true)
	if m.pos.flow != (flowClock{}) {
		t.Error("the old stream still counts after the TV gave its place")
	}
	m.heard.loaded(*now)
	screen.unknown = true
	if _, _, goes := m.asks(screen.say, false); goes {
		t.Error("accepted an unknown position during a load")
	}
}

func TestRemoteResumeEndsTheBroadcastsHold(t *testing.T) {
	m, _, now := playing("lg")
	m.state = "paused"
	m.pos.midRun = *now
	m.goes(memberLook{reply: reply{looked: looked{state: "PLAYING"}, now: *now, at: 498, known: true}})
	if m.pos.held || m.pos.at != 498 {
		t.Errorf("resumed at %v, held %v", m.pos.at, m.pos.held)
	}
}

func TestQueueForgetsThePreviousTVsAnswers(t *testing.T) {
	p := newTable(t).queuePlayer
	now := p.now()
	p.heard.idles, p.heard.unknowns = 2, 1
	p.forget()
	if p.heard.idles != 0 || p.heard.unknowns != 0 {
		t.Error("the next video inherited stopped or missing replies")
	}
	p.state = "playing"
	p.pos.goesOn, p.heard.wentOn = now, now
	p.set("paused", "")
	if !p.pos.goesOn.IsZero() || !p.heard.wentOn.IsZero() {
		t.Error("a pause kept the resume or last movement")
	}
}

func TestQueueLosesEvidenceOfAStall(t *testing.T) {
	p := newTable(t).queuePlayer
	now := p.now()
	p.heard.clock.sameSince = now
	p.unanswered(looked{})
	if !p.heard.clock.sameSince.IsZero() {
		t.Error("a missed reply counted towards a stall")
	}
	p.state = "playing"
	p.heard.clock.sameSince = now
	p.stalls(reply{now: now, looked: looked{state: "PLAYING"}}, true)
	if !p.heard.clock.sameSince.IsZero() {
		t.Error("an unknown position counted towards a stall")
	}
}

func TestLoadWaitsForMovementAndEndsAtTheFirstSettledLook(t *testing.T) {
	p := newTable(t).queuePlayer
	now := p.now()
	p.state = "playing"
	p.tv.screen = &stage{at: 1, closed: make(chan bool, 1)}
	p.heard.loaded(now)
	p.heeds(looked{state: "PLAYING"}, now, queueCount{})
	if p.pos.at != 0 {
		t.Errorf("a single reading moved the new video to %v", p.pos.at)
	}
	p.heeds(looked{state: "PLAYING"}, now.Add(graceLoad+time.Second), queueCount{})
	if p.heard.loadGrace {
		t.Error("still waiting after the load settled")
	}
}

func TestSeekRunsOnThroughAMissingPosition(t *testing.T) {
	p := newTable(t).queuePlayer
	p.state = "playing"
	p.jumped(40)
	p.goesAgain(reply{looked: looked{state: "PLAYING"}, now: p.now()}, queueCount{})
	if p.pos.goesOn.IsZero() || p.pos.runsFrom.IsZero() {
		t.Error("the count after a seek ended without a position")
	}
}

func TestASecondSeekStartsFromWhereTheTVLanded(t *testing.T) {
	p := newTable(t).queuePlayer
	now := p.now()
	p.state = "playing"
	p.tv.screen = &stage{closed: make(chan bool, 1)}
	p.pos.at = 100
	p.jumped(105)
	p.pos.taken.onward = true
	p.arrived(reply{known: true, at: 97}, queueCount{read: now.Add(time.Second)})
	p.arrived(reply{known: true, at: 98}, queueCount{read: now.Add(2 * time.Second)})
	if p.pos.taken.to != 113 || p.pos.taken.from != 98 {
		t.Errorf("second seek: %+v", p.pos.taken)
	}
}

func TestAStopEndsTheLastRun(t *testing.T) {
	p := newTable(t).queuePlayer
	p.heard.wentOn = p.now()
	p.recounts(looked{state: "STOPPED"}, p.now())
	if !p.heard.wentOn.IsZero() {
		t.Error("a stopped clock still counts as moving")
	}
}

func TestConvertedSeekForgetsStoppedReplies(t *testing.T) {
	k := newTable(t)
	k.plays(on("192.0.2.1"), k.film("old.mp4"))

	if k.on.mode != "stream" {
		t.Fatal("expected a conversion")
	}
	k.heard.idles, k.heard.unknowns = 1, 2
	k.do("seek", nil, "30")
	if k.heard.idles != 0 || k.heard.unknowns != 0 {
		t.Error("the new load inherited the last replies")
	}
}
