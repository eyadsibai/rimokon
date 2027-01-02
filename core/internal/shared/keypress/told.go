package keypress

import "context"

type telling struct{}

// Telling has f told of the keys that somebody presses in a remote which runs with ctx, by their names, such as
// PAUSE. Only a remote with a key for Play and another one for Pause tells of them (Pressed): what one key for
// both has done, the TV shows.
func Telling(ctx context.Context, f func(key string)) context.Context {
	return context.WithValue(ctx, telling{}, f)
}

// Pressed is for a remote, as somebody presses this key.
func Pressed(ctx context.Context, key string) {
	if f, ok := ctx.Value(telling{}).(func(string)); ok {
		f(key)
	}
}
