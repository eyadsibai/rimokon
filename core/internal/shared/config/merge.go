package config

// Merging what the tools learned with the config, which wins.

// merged is the learned file's settings under the config's, with the devices where they are now (moved.go).
func merged(learned, conf *Dict) *Dict {
	out := learned.Copy()
	out.Update(conf)
	for _, key := range learned.Keys() {
		if conf.Has(key) && IsTVKey(key) {
			out.SetRecord(key, MergeTV(learned.Record(key), conf.Record(key)))
		}
	}
	return out.followMoves(learned, conf)
}

// MergeTV is a TV's fields from the learned file, overridden by the config's field by
// field; an explicitly empty link to a speaker replaces the learned one too.
func MergeTV(learned, conf *Dict) *Dict {
	out := learned.Copy()
	out.Update(conf)
	return out
}
