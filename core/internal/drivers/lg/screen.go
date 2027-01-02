package lg

import (
	"errors"
	"time"

	"github.com/eyadsibai/rimokon/core/internal/py"
	"github.com/eyadsibai/rimokon/core/internal/shared/image"
)

// caller makes a request on the TV's socket and returns its payload.
type caller func(uri string) (*py.Object, error)

// tvScreenshot is the TV's screen. A TV busy loading an app's artwork can time out one
// capture; the next usually works.
func tvScreenshot(call caller) (*image.Shot, error) {
	const retryDelay = 500 * time.Millisecond
	for attempt := 1; ; attempt++ {
		p, err := call("ssap://tv/executeOneShot")
		if err != nil {
			if attempt == 1 && errors.Is(err, errNoAnswer) {
				time.Sleep(retryDelay)
				continue
			}
			return nil, err
		}
		uri, ok := p.Get("imageUri").(string)
		if !ok {
			return nil, keyError{"imageUri"}
		}
		data, err := image.Fetch(uri, image.MaxFile)
		var shot *image.Shot
		if err == nil {
			shot, err = image.Decode(data)
		}
		if err == nil {
			return shot, nil
		}
		if attempt == 2 {
			return nil, err
		}
		time.Sleep(retryDelay)
	}
}

// oserr includes the error number, reason and quoted file name.
func oserr(err error, path string) string {
	if s, ok := py.OSError(err); ok {
		return s + ": " + py.Repr(path)
	}
	return err.Error()
}

// pyFloat parses a command line number, including underscores between digits.
func pyFloat(s string) (float64, bool) { return py.ParseFloat(s) }
