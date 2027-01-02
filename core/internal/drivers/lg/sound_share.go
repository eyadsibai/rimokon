package lg

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/shared/apps"
	"github.com/eyadsibai/rimokon/core/internal/shared/jsonv"
	"github.com/eyadsibai/rimokon/core/internal/shared/route"
)

// Sound Share is missing from listLaunchPoints even on TVs that can open it.
func (s *session) SystemScreen(query string) (device.App, bool) {
	if query == apps.SoundShare || strings.EqualFold(query, "Sound Share") {
		return device.App{ID: apps.SoundShare, Name: "Sound Share"}, true
	}
	return device.App{}, false
}

const (
	chooseInput = "This TV won't close Sound Share directly. Choose an input with rimokon input."
	absent      = "Sound Share isn't on screen."
	screenWait  = 2 * time.Second
)

func (s *session) screenID(ctx context.Context) (string, error) {
	ctx, cancel := route.WithTimeout(ctx, s.tv.host, screenWait)
	defer cancel()
	a, err := s.Foreground(ctx)
	if err != nil || strings.TrimSpace(a.ID) == "" || a.ID == "?" || a.ID != strings.TrimSpace(a.ID) {
		return "", device.Errorf(device.ErrRefused, "the TV didn't say what's on screen")
	}
	return a.ID, nil
}

// LeaveScreen never reopens a remembered app. The phone may have opened
// Sound Share independently. Only the observed SSAP denial allows a switch.
func (s *session) LeaveScreen(ctx context.Context, screen device.App, home bool) (string, error) {
	previous, visit := s.tv.previousHDMI()
	now, err := s.screenID(ctx)
	if err != nil {
		return "", err
	}
	if now != screen.ID {
		return absent, nil
	}
	_, err = s.tv.callWithin(ctx, "ssap://system.launcher/close", map[string]any{"id": screen.ID}, screenWait)
	if err == nil {
		return s.confirmLeft(ctx, "")
	}
	var refusal tvError
	if !errors.As(err, &refusal) || !closeDenied(refusal) {
		return "", typed(err)
	}

	input := s.ActivityInput(previous)
	canReturn := !home && input != "" && s.stillConnected(ctx, input, previous)
	// Even a refusal can arrive after the viewer has changed apps.
	now, err = s.screenID(ctx)
	if err != nil {
		return "", err
	}
	if now != screen.ID {
		return absent, nil
	}
	if _, live := s.tv.previousHDMI(); !canReturn || live == nil || !os.SameFile(visit, live) {
		return "", device.Errorf(device.ErrRefused, chooseInput)
	}
	if _, err := s.tv.callWithin(ctx, "ssap://tv/switchInput", map[string]any{"inputId": input}, screenWait); err != nil {
		return "", typed(err)
	}
	return s.confirmLeft(ctx, previous)
}

func closeDenied(e tvError) bool {
	if e.code != "" {
		return e.code == "403"
	}
	code, _, _ := strings.Cut(e.text, " ")
	return code == "403"
}

func (s *session) stillConnected(ctx context.Context, input, appID string) bool {
	p, err := s.tv.callWithin(ctx, "ssap://tv/getExternalInputList", nil, screenWait)
	if err != nil {
		return false
	}
	devices, _ := p.Get("devices").([]any)
	for _, raw := range devices {
		d := jsonv.AsObject(raw)
		if d != nil && d.Get("id") == input && d.Get("appId") == appID && inputConnected(d) {
			return true
		}
	}
	return false
}

func (s *session) confirmLeft(ctx context.Context, target string) (string, error) {
	ctx, cancel := route.WithTimeout(ctx, s.tv.host, screenWait)
	defer cancel()
	for {
		id, err := s.screenID(ctx)
		if err != nil {
			return "", err
		}
		if id != apps.SoundShare {
			if target == "" {
				return "Left Sound Share. Bluetooth connection unknown.", nil
			}
			if id == target {
				return fmt.Sprintf("Left Sound Share for %s. Bluetooth connection unknown.", appLabel(id, nil)), nil
			}
			return "", device.Errorf(device.ErrRefused, "another screen opened before the input could be confirmed")
		}
		select {
		case <-ctx.Done():
			return "", device.Errorf(device.ErrRefused, "couldn't confirm leaving Sound Share. Check the TV before choosing an input.")
		case <-time.After(150 * time.Millisecond):
		}
	}
}
