package installer

import (
	"os"
	"strings"
	"testing"
)

// fromV013 is a checkout after its `git pull`: what v0.13.0's installer had built in it, and the links that led there.
// The links cast, dlna and tv-screen themselves came from Git, and went with the pull.
func fromV013(t *testing.T) (f *fixture, links []string) {
	t.Helper()
	f = newFixture(t)
	writeFile(t, f.srcPath(".local/bin/beam"), "v0.13.0\n", 0o755)
	writeFile(t, f.srcPath(".local/bin/.beam-installer-v1/build.lock"), "", 0o600)
	if err := os.Link(f.srcPath(".local/bin/beam"), f.srcPath(".local/bin/.beam-installer-v1/beam")); err != nil {
		t.Fatal(err)
	}
	for rel, target := range map[string]string{
		".local/bin/beam": ".local/bin/beam", ".local/bin/rimokon": ".local/bin/beam", ".local/bin/cast": ".local/bin/cast",
		".local/bin/dlna": ".local/bin/dlna", ".local/bin/tv-screen": ".local/bin/tv-screen",
		".local/share/bash-completion/completions/beam": ".local/share/bash-completion/completions/beam",
	} {
		symlink(t, f.srcPath(target), f.homePath(rel))
		links = append(links, rel)
	}
	return f, links
}

func TestUpdateFromTheProgramCalledBeam(t *testing.T) {
	f, links := fromV013(t)
	mine := f.homePath(".local/bin/mine")
	writeFile(t, mine, "mine\n", 0o755)
	f.wantCode(0)
	wantLink(t, f.homePath(programRel), f.srcPath(programRel))
	wantFile(t, f.homePath(programRel), "new rimokon\n")
	for _, rel := range links {
		if rel != programRel {
			wantAbsent(t, f.homePath(rel))
			if !strings.Contains(f.out.String(), "removed "+rel+"\n") {
				t.Errorf("it doesn't say that %s is gone: %q", rel, f.out.String())
			}
		}
	}
	for _, rel := range oldBuild {
		wantAbsent(t, f.srcPath(rel))
	}
	wantFile(t, mine, "mine\n")
}

// Somebody else's links lead into the checkout here: they go on running the old program until they're changed.
func TestBuildOnlyKeepsTheProgramThatLinksLeadTo(t *testing.T) {
	f, links := fromV013(t)
	f.wantCode(0, "--build-only")
	if want := ".local/bin/beam is from before v0.14.0, and a link to it goes on running that: link .local/bin/rimokon instead, then delete it\n"; f.err.String() != want {
		t.Errorf("build-only said %q, not %q", f.err.String(), want)
	}
	wantFile(t, f.srcPath(programRel), "new rimokon\n")
	wantFile(t, f.homePath(programRel), "v0.13.0\n")
	for _, rel := range links {
		if _, err := os.Lstat(f.homePath(rel)); err != nil {
			t.Error(err)
		}
	}
}

// A build that fails leaves the old program where its links lead.
func TestAFailedUpdateKeepsTheProgramCalledBeam(t *testing.T) {
	f, _ := fromV013(t)
	f.commands.buildErr = fakeExit(1)
	f.wantCode(1)
	wantFile(t, f.homePath(programRel), "v0.13.0\n")
	wantFile(t, f.homePath(".local/bin/beam"), "v0.13.0\n")
}
