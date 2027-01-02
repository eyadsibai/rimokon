# Rimokon speed and size

Every number here comes from a run you can repeat with the commands below it. The TVs are simulators on the same computer, so nothing includes Wi-Fi or the time a real TV takes to answer. None of them is from a real TV.

## A command, from start to finish

Measured on 25 December 2026, on an AMD Ryzen 9 8945HS with Linux 7.3.10-4-omarchy. The program was built with Go 1.27.4 from the source between v0.13.0 and v0.14.0, the way a release is built. It was one statically linked file of 18,391,200 bytes (18.4 MB). On 2 January 2027, built the same way, it was 22,270,112 bytes (22.3 MB). Programs some commands use, such as FFmpeg for casting, are separate.

**These times are from before the program's start got cheaper** ([#185](design/daemon-185-measurements.md)), so most of them are too high now. On a simulated Samsung, a key press by one command went from 10.4 to 5.8 ms with that. The check below also times `rimokon status --json`, and a key through an open remote from the press until the simulated TV has it. The table doesn't have those two yet.

Each line is 200 runs, after five that don't count. A new process starts each time, 50 ms after the last one ended. The clock starts just before the process does. For the volume, it stops when the simulated TV has the new level, which is looked at every 0.2 ms. For the others, it stops when the command has ended. The run had eight processor threads at the lowest priority (nice 19), on a computer that was also doing other work.

| What was timed | Median | 90th percentile |
| --- | ---: | ---: |
| `rimokon vol up` or `down`, simulated LG | 12.1 ms | 14.7 ms |
| `rimokon vol up` or `down`, simulated Samsung | 13.3 ms | 16.0 ms |
| `rimokon vol up` or `down`, simulated Roku | 10.7 ms | 12.7 ms |
| `rimokon vol up` or `down`, simulated Android TV | 264.8 ms | 267.4 ms |
| `rimokon status`, simulated LG | 13.0 ms | 15.7 ms |
| `rimokon status`, simulated Samsung | 12.0 ms | 19.4 ms |
| `rimokon status`, simulated Roku | 10.4 ms | 11.4 ms |
| `rimokon status`, simulated Android TV | 316.8 ms | 319.8 ms |
| `rimokon version`, no TV | 8.8 ms | 10.9 ms |

An Android TV takes longer on purpose. It sets up an input device for each new connection and can lose a key that comes too soon, so Rimokon waits 250 ms after connecting. A remote that stays open connects once, so it waits once.

### Repeat it

You need Linux, Go and the repository. The check puts itself in a network with only loopback, so it can't reach a real TV. It takes about ten minutes.

```sh
cd core
CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /tmp/rimokon-speed/rimokon ./cmd/rimokon
stat -c %s /tmp/rimokon-speed/rimokon
RIMOKON_BIN=/tmp/rimokon-speed/rimokon RIMOKON_MEASURE_SPEED=200 nice -n 19 taskset -c 0-7 go test -count=1 -timeout 30m -v -run TestSpeed ./internal/contract/speed
```

`RIMOKON_MEASURE_SPEED` is how many runs count, and `taskset` picks the processor threads. Without it, the same check runs each command once, to see that the TV really does what is timed: that's what CI does. `RIMOKON_MEASURE_DELAY=5ms` makes the way to the TV and back 10 ms longer, about as a good Wi-Fi does. It needs `tc` from iproute2.

## v0.13.0: starting the CLI

These measurements use the [published v0.13.0 Linux amd64 executable](https://github.com/eyadsibai/rimokon/releases/tag/v0.13.0).
It is 15,265,952 bytes (14.56 MiB), statically linked and stripped. Its build
metadata reports Go 1.27.5, `CGO_ENABLED=0` and revision `f8c76777`. Optional
external programs for specific commands are separate from this file.

On 23 December 2026, on an AMD Ryzen 9 8945HS running Linux 7.3.10-4-omarchy,
each command started 205 fresh processes. The first five warmed the filesystem
cache. These are the nearest-rank median and 90th percentile of the other
200 calls, and the largest resident set of any of those children. Each timing
includes starting the process and waiting for it to exit. Output went to the
null device. Background work on this shared computer can affect the results.

| Command | Median | 90th percentile | Peak RSS |
| --- | ---: | ---: | ---: |
| `rimokon version` | 6.249 ms | 7.942 ms | 15.68 MiB |
| `rimokon --help` | 5.935 ms | 7.236 ms | 15.74 MiB |
| `rimokon help all` | 5.836 ms | 6.847 ms | 15.74 MiB |

### Repeat on Linux

Download `rimokon-linux-amd64` and `SHA256SUMS` from the release into a new
scratch directory. Check the hash before executing the binary. Copy it to a file
called `rimokon`, as below: it doesn't run under another name.

```sh
grep "  rimokon-linux-amd64$" SHA256SUMS | sha256sum --check - || exit 1
cp rimokon-linux-amd64 rimokon
chmod 700 rimokon
stat -c %s rimokon
file rimokon
go version -m rimokon
```

Save this timing program as `startup.go` in that directory. Run it inside a
private network namespace with only loopback, an empty scratch HOME and
fresh XDG directories. The original run used CPUs 0–2 and nice 19.

```go
package main

import (
	"fmt"
	"os"
	"os/exec"
	"sort"
	"syscall"
	"time"
)

func main() {
	for _, args := range [][]string{{"version"}, {"--help"}, {"help", "all"}} {
		var ms []float64
		var peak int64
		for i := -5; i < 200; i++ {
			c := exec.Command(os.Args[1], args...)
			c.Env = []string{"PATH=/usr/bin:/bin", "RIMOKON_NO_DISCOVERY=1"}
			for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_RUNTIME_DIR",
				"XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME"} {
				c.Env = append(c.Env, name+"="+os.Getenv(name))
			}
			start := time.Now()
			if err := c.Run(); err != nil {
				panic(err)
			}
			elapsed := float64(time.Since(start)) / 1e6
			if i >= 0 {
				ms = append(ms, elapsed)
				peak = max(peak, c.ProcessState.SysUsage().(*syscall.Rusage).Maxrss)
			}
		}
		sort.Float64s(ms)
		fmt.Printf("%v median=%.3f p90=%.3f peak=%.3f MiB\n", args, ms[99], ms[179], float64(peak)/1024)
	}
}
```

```sh
nice -n19 taskset -c 0-2 go run startup.go "$PWD/rimokon"
```

## While nobody presses anything

The bar and the windows start Rimokon for each look at the TV, and it ends when it has the answer. On Linux, one program stays for the media keys while the bar is there, and a few more while a remote is open. With only the bar open, all of that took less than a tenth of a percent of one processor core on our simulated TVs, and with a remote open about a quarter of a percent. What the bar and the windows take themselves isn't in it. [The study of a background service](design/daemon-185-measurements.md) has the numbers for each kind of TV, how long a key takes through an open remote, and the commands that measure it again.

## What remains unmeasured

The same commands on a real TV over Wi-Fi. That needs a run on real hardware.
There is no comparison with the pre-Go v0.7.0 release here.
