package installer

import (
	"os"
	"path/filepath"
)

const (
	oldMPRISRel    = ".config/systemd/user/beam-mpris.service"
	newMPRISRel    = ".config/systemd/user/rimokon-mpris.service"
	newMPRISSource = "examples/systemd/rimokon-mpris.service"
)

func (s *session) ownedMPRISLink(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return false
	}
	target, err := filepath.EvalSymlinks(path)
	return err == nil && target == s.source(newMPRISSource)
}

func (s *session) managedUnitDir() (bool, error) {
	dir := filepath.Dir(s.home(oldMPRISRel))
	physical, err := filepath.EvalSymlinks(dir)
	if os.IsNotExist(err) {
		return false, nil
	}
	return physical != dir, err
}

// removeMPRISUnit takes out the links to our unit: rimokon-mpris.service, and beam-mpris.service
// beside it, which v0.13.0 made of a copy it knew.
func (s *session) removeMPRISUnit() error {
	old, next := s.home(oldMPRISRel), s.home(newMPRISRel)
	if !s.ownedMPRISLink(next) {
		return nil
	}
	managed, err := s.managedUnitDir()
	if err != nil || managed {
		return err
	}
	if err := s.checkDestinationParent(next); err != nil {
		return err
	}
	wants := filepath.Join(filepath.Dir(next), "graphical-session.target.wants")
	physical, err := filepath.EvalSymlinks(wants)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err == nil && physical == wants {
		for _, unit := range []string{filepath.Base(old), filepath.Base(next)} {
			path := filepath.Join(wants, unit)
			// Remove only enable links that still resolve to our own unit.
			if s.ownedMPRISLink(path) {
				if err := os.Remove(path); err != nil {
					return err
				}
			}
		}
	}
	if link, err := os.Readlink(old); err == nil && link == "rimokon-mpris.service" {
		if err := os.Remove(old); err != nil {
			return err
		}
	}
	return os.Remove(next)
}
