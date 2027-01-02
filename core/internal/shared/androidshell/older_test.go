package androidshell

import (
	"strings"
	"testing"
	"time"
)

// A session's first line ends with (userId=N) from Android 8 on, with (uid=N) in Android 7, and with nothing in 5 and
// 6. (AOSP: MediaSessionRecord.dump of android-5.1.1_r1, android-6.0.1_r1, android-7.1.2_r1 and android-8.0.0_r1.)
func TestSessionsOfOlderAndroids(t *testing.T) {
	now := session1("a.film", true, 2, 60000, 0, "0", "A Film, null, null")
	for name, end := range map[string]string{"Android 5": "", "Android 7": " (uid=0)", "Android 8": " (userId=0)"} {
		dump := "1.0 1\n" + strings.Replace(now, " (userId=0)", end, 1)
		if p := PlayingFrom(dump, nil); p == nil || p.Package != "a.film" || p.Title != "A Film" || p.Position != time.Minute {
			t.Errorf("%s: %+v", name, p)
		}
	}
}
