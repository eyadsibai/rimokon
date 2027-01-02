`voice-synthetic.pcm` is sound made by a formula: nobody was recorded for it. It is a triangle wave of
14,336 samples, signed 16-bit little-endian, 8 kHz, one channel. For sample `i`, let `p = i % 80` and
`n = min(p, 80 - p)`; the sample is `(n - 20) * 600`. Its 28,672 bytes are one piece of 20 KiB, the largest
that a TV takes, and one of 8 KiB, the smallest.

`voice.go` says how the simulator takes it. It counts the bytes and keeps their digest, never the sound.
