# AirPlay audio feasibility study (#38)

**Not built: a study.** On 2 January 2027 a real LG TV took the sound ([what happened](#on-a-real-lg-tv)). Whether Rimokon gets AirPlay isn't decided yet.

The local try/report phase of [#38](https://github.com/eyadsibai/rimokon/issues/38) leaves product integration for a later design decision. Test date 2026-12-22. The receiver and senders of that phase ran on the same Linux computer, with a synthetic sound captured to a file inside sealed network namespaces. No real speaker, television, microphone, sound card, account, or home-network discovery was used in it.

## Results

| Sender and receiver | Session | Result |
|---|---|---|
| pyatv 0.18.0 → Shairport Sync 5.9 classic | AirPlay 1 RAOP, NTP-style timing, PCM at 44.1 kHz, 16 bit, stereo | Playback passed. Sender exit 0 in 5.855 s, 970,184 bytes captured, 39 full 100 ms windows with the expected tone. |
| Same, with a configured test-only receiver password | AirPlay 1 digest challenge | Incorrect password reached the receiver, which returned 401. Exit 1, zero PCM. Correct password exit 0 in 6.211 s, 969,804 bytes captured with the expected tone. |
| pyatv 0.18.0 → Shairport Sync 5.9 AirPlay 2, NQPTP 1.2.9 | Transient HAP, AirPlay 2 realtime, NTP timing | The dependency resolver selected srptools 2.0.0 and transient pairing raised a constructor `TypeError`. After pinning srptools 1.0.1, pairing reached the encrypted RTSP stream. The receiver refused `SETUP` with HTTP 400 and explicitly reported that it cannot handle NTP streams. Exit 1, zero PCM. |
| Music Assistant airplay-cli v0.5.31 → Shairport Sync 5.9 AirPlay 2, NQPTP 1.2.9 | Native transient HAP, PTP timing, buffered ALAC (type 103), 44.1 kHz, 16 bit, stereo | Playback passed. Native session and stream setup, clock-ready, START, EOF and STOP acknowledgements. Exit 0, 746,704 bytes of decoded receiver PCM with the expected tone. |

The actual classic receiver output was 242,546 stereo frames (5.500 s including leading/trailing silence). A four-second, 997 Hz sine wave was supplied. A spectral check of the captured PCM found 39 full 100 ms windows with at least 90% of signal energy at 997 Hz and matching stereo channels. Observed minimum tone-energy ratio was 0.998. The successful password case gave 39 windows and a minimum ratio of 0.999. Capture contains padding. Sender wall time, receiver buffering and audible timing on real hardware are separate measurements. The AirPlay 2 capture was 186,676 frames (4.233 s), with 39 full tone windows and minimum tone-energy ratio 0.999. Its full sender procedure took 10.401 s including connection, clock readiness, start and teardown. The receiver explicitly reported incoming ALAC decoding. An independent repeat of the PTP procedure also exited 0 (10.410 s, 750,496 PCM bytes, 187,624 frames, 39 full tone windows and minimum energy ratio 0.998). A silent four-second file and a four-second 881 Hz tone each gave zero qualifying windows and a failed check. The first three captures passed again. The stdout backend proves decoded sample output. Synchronization at a loudspeaker remains unmeasured.

## On a real LG TV

On 2 January 2027 an LG C1 (webOS 6, firmware 03.53.45, AirPlay SDK 2.3.1-f.1) got a quiet tone from airplay-cli v0.5.31 and, once, a video's address from pyatv 0.18.0. The trial took three minutes. It ended when somebody began to use the TV.

| Tried | What happened |
|---|---|
| Sound in the buffered stream, timed by PTP | **The TV took it.** It was connected after 1.0 s, and the clock was ready after 2.8 s |
| Sound in the live stream, timed by PTP | **The TV took it.** It was connected after 0.8 s, and the clock was ready after 2.6 s |
| Sound timed by NTP | The TV accepted the session, and then gave the stream's `SETUP` no answer for 8 s. A new connection a second later got no answer for 8 s either. After 40 s all was well again |
| A video's address | Not settled. The TV answered pyatv's first `SETUP` with 403, as pyatv had no credentials, and never fetched the address |

- The TV took the sound with transient pairing. It showed no code, and no pairing was stored here.
- It showed its AirPlay page with the sender's name, and said that its app is `airplay`. Its own volume stayed as it was. At the end it went back to what was on before.
- By the one try with NTP, this TV needs PTP, and with it UDP 319 and 320. The computer of the trial lets every program use ports from 123 up. By default, Linux asks for more rights below 1024.
- Nobody listened, so it isn't known whether the sound could be heard. After the try with NTP the TV was muted. Either the broken-off session left it so, or somebody pressed mute.

## What this means for Rimokon

- Audio and video URL playback need separate protocol routes. RAOP transmits audio with RTSP session control and timed RTP packets. AirPlay URL playback asks a receiver to fetch a media URL. [AirPlay protocols](https://pyatv.dev/documentation/protocols/)
- AirPlay 1 audio works in the independent receiver test. The receiver detected uncompressed PCM from this sender. The AirPlay 2 test proved buffered ALAC decoding at the same rate and bit depth. Classic ALAC, AAC, other sample rates, and receiver volume response remain separate tests. `ignore_volume_control` was set for waveform comparison.
- AirPlay 2 compatibility depends on its timing mode as well as pairing, encryption and codec. pyatv's current realtime stream setup specifies NTP. Shairport Sync 5.9 accepts PTP for AirPlay 2. The independent PTP-capable sender succeeded through actual receiver decoding. A successful transient handshake alone is insufficient evidence of playback. [pyatv v0.18.0 AirPlay 2 stream setup](https://github.com/postlund/pyatv/blob/v0.18.0/pyatv/protocols/raop/protocols/airplayv2.py), [Shairport Sync NTP limitation](https://github.com/mikebrady/shairport-sync/issues/1738)
- The tested classic password is a synthetic receiver password, distinct from a four-digit TV pairing PIN or persistent HomeKit pair-verify. The LG took the sound with transient pairing. Pairing with a PIN wasn't tried on a real receiver. The external pyatv client is a study tool only. It introduced a dependency compatibility problem in the scratch environment. Its `srptools>=0.2.0` requirement needs a compatible pin if used for future experiments. [pyatv 0.18.0](https://github.com/postlund/pyatv/tree/v0.18.0)
- AirPlay 2 PTP needs an additional timing service and access to privileged UDP ports 319 and 320 in the tested receiver implementation. The lab obtained those ports using a newly created rootless network namespace. A PTP sender also binds those ports. Running both endpoints in a single network namespace produced a UDP 319 collision and NTP fallback, which the receiver refused. Isolating each endpoint in its own private namespace with a virtual link removed the collision. An ordinary Rimokon process cannot assume those privileges or alter the host's network permissions. [NQPTP](https://github.com/mikebrady/nqptp/tree/ab8fb67483411640fd7f1e193889482f2421c37c)
- Music Assistant's current C airplay-cli supports both protocol families and PTP/NTP timing. It is a useful independent reference. Its GPL-3.0 license, platform binaries, privileged timing ports and credential-bearing `--auth` argument need separate review before any product adoption. The local transient session required no stored credentials. A future Rimokon integration needs a private credential channel and a deliberate pairing lifecycle. [airplay-cli v0.5.31 source](https://github.com/music-assistant/airplay-cli/tree/4ac72b24eda698b0e4bf65c2e3ee66d59f05967e)
- The receiver here is audio-only. `play_url` was tried once on the LG and isn't settled. It wasn't tried on Samsung, Roku or Apple TV. UxPlay supports receiver-side mirroring and some YouTube HLS reception. That does not establish general-purpose video URL playback or a Linux mirroring sender. Rimokon's existing Sunshine/Moonlight screen path remains relevant. [UxPlay](https://github.com/FDH2/UxPlay)

## Reproduce the local test

[run.sh](airplay-local/run.sh) gives both kinds of test a place of their own: a network that nobody else is on, no sound, no system service to ask, and a home in memory, which is gone at the end. It needs Linux, `unshare`, `nsenter`, `ip`, `ss` and FFmpeg, and no root. It downloads and installs nothing, and it asks for no address. Keep the sources and builds below in a private folder, such as `$HOME/.cache/rimokon-scratch/airplay-38`. That folder is `$scratch` here. Then, from the repository:

```sh
nice -n 19 taskset -c 0-3 docs/design/airplay-local/run.sh classic "$scratch"
nice -n 19 taskset -c 0-3 docs/design/airplay-local/run.sh airplay2 "$scratch"
```

The sender is airplay-cli in both. The results above with pyatv, and the one with a password, were made by hand in December. On 2 January 2027 `run.sh` passed both tests with the builds of December. The classic receiver gave 185,310 frames with 40 full tone windows and a lowest ratio of 0.952. The AirPlay 2 receiver gave 187,514 frames with 39 windows and 0.998.

### Tool inputs

| Input | Pin | SHA-256 of fetched artifact |
|---|---|---|
| Shairport Sync source | [5.9 / 43e5463](https://github.com/mikebrady/shairport-sync/tree/43e54632377e80e9486aa09a9cadcc057bf50c3e) | `0953f210e3e848a920ca5702a534df766574471c3112b3851f7ccb98d6d5f93d` for the commit tarball |
| libconfig source | [v1.8.3](https://github.com/hyperrealm/libconfig/tree/v1.8.3) | `683f723d647befcdb36e1a4a61a83ae8c89dc7959ca872a7407b6c8152104162` for the tag tarball |
| NQPTP source | [1.2.9 / ab8fb67](https://github.com/mikebrady/nqptp/tree/ab8fb67483411640fd7f1e193889482f2421c37c) | `3e90e2ea1f52f5c1559a5a46b2cdadb46ac6532a08a34f8cd7e77aa39f6a90c7` for the commit tarball |
| Music Assistant sender binary | [v0.5.31 release](https://github.com/music-assistant/airplay-cli/releases/tag/v0.5.31), linux-x86_64 | `e1a53d34232f58e9f564bfcbba5280c6d44c3a8882505978f088adfac4bf64ce`, verified against release SHA256SUMS |
| pyatv scratch client | [0.18.0](https://github.com/postlund/pyatv/tree/v0.18.0), srptools 1.0.1, CPython 3.12 | Resolved in an isolated virtual environment from PyPI |

The libconfig dependency was missing locally. Build it into the scratch prefix with CMake, with examples, C++ and tests disabled, and set `PKG_CONFIG_PATH` and `LD_LIBRARY_PATH` to that prefix. No system packages or services need to be installed by this experiment. The other build dependencies used available local FFmpeg, OpenSSL, Avahi, libplist, libsodium, libgcrypt, popt and autotools.

Build separate receiver trees from the pinned Shairport source. Its `metadata` mDNS backend publishes the advertised service as metadata only, allowing explicit connections without even running mDNS in the private test network. Compile the stdout backend and leave audio-device backends disabled. A local metadata FIFO receives the service capabilities.

```bash
# Build the missing library only into the scratch prefix.
cmake -S "$scratch/libconfig" -B "$scratch/libconfig-build" \
  -DBUILD_EXAMPLES=OFF -DBUILD_TESTS=OFF -DBUILD_CXX=OFF \
  -DCMAKE_INSTALL_PREFIX="$scratch/libprefix"
cmake --build "$scratch/libconfig-build" -j4
cmake --install "$scratch/libconfig-build"
export PKG_CONFIG_PATH="$scratch/libprefix/lib/pkgconfig:$scratch/libprefix/lib64/pkgconfig"
export LD_LIBRARY_PATH="$scratch/libprefix/lib:$scratch/libprefix/lib64"

# In the classic receiver source tree, $scratch/shairport-sync
autoreconf -fi
./configure --prefix="$scratch/classic-prefix" --with-ssl=openssl \
  --with-stdout --with-ffmpeg --with-metadata --with-metadata-pipe \
  --without-configfiles
make -j4

# In the separate AirPlay 2 receiver source tree, $scratch/shairport2
autoreconf -fi
./configure --prefix="$scratch/ap2-prefix" --with-airplay-2 \
  --with-ssl=openssl --with-stdout --with-avahi --with-metadata \
  --with-metadata-pipe --without-mrp-relay --without-configfiles
make -j4

# In the NQPTP source tree, $scratch/nqptp
autoreconf -fi
./configure --prefix="$scratch/nqptp-prefix"
make -j4
```

`run.sh` uses the programs directly from their build trees. It looks for the classic receiver in `$scratch/shairport-sync`, for the AirPlay 2 receiver in `$scratch/shairport2`, for NQPTP in `$scratch/nqptp`, for libconfig in `$scratch/libprefix` and for the sender as `$scratch/cliairplay`. AirPlay 2 Shairport and NQPTP both reported shared memory interface version 11. Build logs and hashes can be retained under scratch. For a run with pyatv, in a virtual environment that's only for the test, pin `pyatv==0.18.0` and `srptools==1.0.1`. Rimokon itself remains independent of Python.

### Audio input and receiver output

The sound is a tone of 997 Hz for four seconds, which FFmpeg makes. The receiver writes what it decodes to a file, `classic.pcm` or `airplay2.pcm` in `$scratch`, and the logs of both ends are beside it. Check the file with the waveform program below. No microphone or audio device is used.

For the password case of December, the receiver had a synthetic password in its private config, and pyatv had `pw=true` among the service properties. It gave a wrong test-only password first, and then the correct one, with pyatv's `--raop-password`. The first command has to yield a receiver 401, a nonzero exit and zero output bytes before the second one counts. Real credentials must use private storage rather than argv or logs in a future Rimokon implementation.

For AirPlay 2, `run.sh` gives NQPTP a fresh tmpfs at `/dev/shm`, so it can't meet shared memory of the host. In a network of its own it may also bind UDP 319 and 320 without root. The receiver has `service_type = "airplay2"`, `port = 7000` and a `nqptp_shared_memory_interface_name` of its own. Once it listens, the script reads the `ft=` feature mask from its `_raop._tcp` service metadata. The mask was `0x405C4A00,0x5C340`. With pyatv, the receiver's log identifies NTP timing and the refusal of the first `SETUP`.

### Independent AirPlay 2 sender

The single-namespace PTP attempt was a useful negative control. The sender selected native AirPlay 2 with PTP and buffered audio, but its attempt to bind UDP 319 collided with the receiver's NQPTP. It fell back to NTP and received the same HTTP 400. Do not infer a protocol limitation from two servers competing for the same local port.

So `run.sh` gives the receiver a second network. A virtual cable joins the two, with the reserved test addresses `192.0.2.1/30` and `192.0.2.2/30` at its ends. There is nothing else in either network but its own loopback, and neither has a default route or a physical interface. Both share the test's own `/dev/shm`.

Use the official airplay-cli release binary only after verifying its digest above and checking `--check` prints the pinned version. It gets the tone as raw PCM. `run.sh` extracts both the advertised feature mask (`ft`) and model (`am`) from the owned receiver's `_raop._tcp` metadata. The model is relevant to clock readiness. In the negative attempt with the mask alone, native PTP session and stream setup succeeded but the sender reported a stalled clock and the test stopped before sending audio. NQPTP passively follows clock broadcasts, and the sender recognizes this behavior specifically for `ShairportSync`. Supplying the actual advertised model (rather than inventing a clock-ready delay) selected that readiness rule on the successful run.

In this experiment clock readiness was projected about 800 ms after connect, with zero probe exchanges as expected for Shairport Sync. The script writes `START_UNIX_MS=0` and `ACTION=START` to the sender's command FIFO. It waits for the acknowledged start and the EOF, leaves two seconds for the last buffered sound, sends `ACTION=STOP`, and wants `[STATUS] stopped` and exit 0. Do not assume that every receiver behaves like this passive PTP implementation or that the projected clock readiness proves acoustic synchronization. [Sender command protocol and readiness behavior](https://github.com/music-assistant/airplay-cli/blob/4ac72b24eda698b0e4bf65c2e3ee66d59f05967e/README.md)

### Waveform check

Receiver output is headerless little-endian signed 16-bit PCM, stereo, 44.1 kHz. Divide the captured samples into 4,410-frame windows. For the left channel in each window, compute sum of squared sample amplitudes and the squared magnitude of the Fourier projection onto 997 Hz. Use `2 * (real² + imag²) / (4410 * energy)` as the tone-energy ratio. Count a window if RMS is over 100 integer units, that ratio is over 0.90 and RMS of left-minus-right is below 20. Require at least 35 windows (3.5 s). Count and compare sample frames to validate the decoded content. The complete four-second tone can straddle window boundaries.

The standalone Go check below only reads a file. Save it in `$scratch` as `pcmcheck.go`. Run `go run pcmcheck.go airplay2.pcm` there with `GOTOOLCHAIN=local` and `GOPROXY=off`.

```go
package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
)

func main() {
	if len(os.Args) != 2 {
		panic("usage: pcmcheck <raw s16le stereo 44100 PCM>")
	}
	b, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	if len(b)%4 != 0 {
		panic("partial stereo frame")
	}
	const rate = 44100
	const block = rate / 10
	frames := len(b) / 4
	first, tone := -1, 0
	maxRMS, minRatio := 0., 1.
	for i := 0; i+block <= frames; i += block {
		var sum, real, imag, diff float64
		for n := 0; n < block; n++ {
			x := float64(int16(binary.LittleEndian.Uint16(b[(i+n)*4:])))
			y := float64(int16(binary.LittleEndian.Uint16(b[(i+n)*4+2:])))
			phase := 2 * math.Pi * 997 * float64(n) / rate
			real += x * math.Cos(phase)
			imag += x * math.Sin(phase)
			sum += x * x
			diff += (x - y) * (x - y)
		}
		rms := math.Sqrt(sum / block)
		if rms > maxRMS {
			maxRMS = rms
		}
		ratio := 2 * (real*real + imag*imag) / (block * sum)
		if rms > 100 && ratio > .9 && math.Sqrt(diff/block) < 20 {
			if first < 0 {
				first = i / block
			}
			tone++
			if ratio < minRatio {
				minRatio = ratio
			}
		}
	}
	fmt.Printf("frames=%d duration=%.3fs tone_windows=%d first_tone=%.1fs max_rms=%.1f min_tone_energy_ratio=%.3f\n", frames, float64(frames)/rate, tone, float64(first)/10, maxRMS, minRatio)
	if tone < 35 {
		os.Exit(1)
	}
}
```

## Next phase

1. Confirm hardware support by explicitly selected receiver and advertised capabilities. Capture a protocol refusal separately from an accepted session with silence. mDNS `_raop._tcp` and `_airplay._tcp` provide different service properties and dynamic ports, so do not assume device kind from the brand or port alone. Avoid automatic discovery or wake as a side effect of other commands.
2. Verify classic and AirPlay 2 audio independently on real LG and Samsung models with the lead. On the LG, AirPlay 2 was taken on 2 January 2027. Audible output, stop, volume and latency are still open there, and so are saved pairing and the classic protocol. Check network access settings, fresh pairing and saved pairing, refusal after changed identity, audible output, stop, volume, and latency. Add a deterministic native Go simulator and contract coverage before implementing any product path. Keep a shared timing abstraction only if multiple devices actually need it.
3. Evaluate `play_url` separately with a synthetic video hosted by a test-owned server and a real explicitly authorized receiver. The sender is a small one in Go that pairs first, as the sound did. Prove the fetch, actual displayed content, position, pause, seek, and teardown. The server must remain scoped to the target and protect any media URL credentials. Record hardware/model and firmware compatibility before adding a caster route.
4. Preserve the Go-only Rimokon runtime. If a native sender needs external encoders or a PTP service, dependencies and privileges require separate design approval. The receiver's timing and authentication support determine whether a route is feasible. Hardware compatibility requires that separate evidence even though both software receiver paths now have verified audio output. Coordinate HAP and AirPlay transport with the native Apple TV design in [#14](https://github.com/eyadsibai/rimokon/issues/14). Companion remote control and app commands are distinct from the shared audio transport.
