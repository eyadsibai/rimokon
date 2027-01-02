//go:build linux || darwin

package settings

import (
	"strings"
	"testing"
)

func TestLists_TheTVsAndTheSpeakers(t *testing.T) {
	h := newHome(t)
	h.write(usual, nil)
	h.Rimokon("tvs").Want(0, tvs, "")
	h.Rimokon("tvs", "--json").Want(0, tvsJSON, "")
	h.Rimokon("speakers").Want(0, speakers, "")
	h.Rimokon("speakers", "--json").Want(0, speakersJSON, "")
	h.wantConf(usual) // only read
}

func TestLists_ATVPickedForTheCommandIsTheCurrentOne(t *testing.T) {
	h := newHome(t)
	h.write(usual, nil)
	bed2 := strings.Replace(strings.Replace(tvs, "* living", "  living", 1), "  bed2", "* bed2", 1)
	for _, c := range []struct{ args, env []string }{
		{[]string{"-t", "bed2", "tvs"}, nil}, {[]string{"--tv=bed2", "tvs"}, nil}, {[]string{"--tv", "samsung", "tvs"}, nil},
		{[]string{"tvs"}, []string{"RIMOKON_TV=bed2"}}, {[]string{"-t", "bed2", "tvs"}, []string{"RIMOKON_TV=bedroom"}},
	} {
		h.With(c.env...).Rimokon(c.args...).Want(0, bed2, "")
	}
}

func TestLists_ACurrentTVThatsGoneMarksNone(t *testing.T) {
	// rimokon mcp and rimokon web check a name against this list, so it answers whatever RIMOKON_TV says
	h := newHome(t)
	none := strings.Replace(tvs, "* living", "  living", 1)
	h.write(strings.Replace(usual, "default = 'living'", "default = 'garage'", 1), nil)
	h.Rimokon("tvs").Want(0, none, "")
	h.Rimokon("tvs", "--json").Want(0, strings.ReplaceAll(tvsJSON, "true", "false"), "")
	h.Rimokon("speakers", "--json").Want(0, speakersJSON, "")
	h.write(usual, nil)
	h.Rimokon("-t", "garage", "tvs").Want(0, none, "")
	h.Rimokon("-t", "bed", "tvs").Want(0, none, "") // the start of two names
}

func TestLists_NothingSetUp(t *testing.T) {
	h := newHome(t)
	for _, gone := range []bool{false, true} {
		if gone {
			h.remove(configFile)
		} else {
			h.write("", nil)
		}
		h.Rimokon("tvs").Want(0, "", "rimokon: no TV is set up yet; run: rimokon setup\n")
		h.Rimokon("tvs", "--json").Want(0, "[]\n", "")
		h.Rimokon("speakers").Want(0, "", "rimokon: no speaker is set up yet; run: rimokon setup\n")
		h.Rimokon("speakers", "--json").Want(0, "[]\n", "")
	}
}

func TestLists_TheOrderOfATVsFields(t *testing.T) {
	h := newHome(t)
	h.write("[tv.living]\ncast = 'abc-1'\nspeaker = 'den'\nmac = 'aa:bb:cc:dd:ee:ff'\nkind = 'lg'\nhost = '127.0.0.20'\n[tv.odd]\n", nil)
	h.Rimokon("tvs").Want(0, "* living         lg         127.0.0.20       mac=aa:bb:cc:dd:ee:ff  speaker=den  cast=abc-1\n"+
		"  odd            ?\n", "")
}

func TestLists_JSONIsASCII(t *testing.T) {
	h := newHome(t)
	h.write("[tv.living]\nextra.room = 'télé'\nkind = 'lg'\nhost = '127.0.0.20'\n", nil)
	h.Rimokon("tvs", "--json").Want(0, "[{\"name\": \"living\", \"room\": \"t\\u00e9l\\u00e9\", \"kind\": \"lg\", \"host\": \"127.0.0.20\", "+
		`"current": true}]`+"\n", "")
}

func TestLists_AnythingAfterThemIsRefused(t *testing.T) {
	h := newHome(t)
	h.write(usual, nil)
	for _, args := range [][]string{{"tvs", "--yaml"}, {"tvs", "--json", "living"}, {"speakers", "arc"}} {
		h.Rimokon(args...).WantMatch(2, "", `(?s).*\S.*`)
	}
}

func TestLists_AConfigThatIsntTextIsSaid(t *testing.T) {
	h := newHome(t)
	h.File(configFile, "default = \xff\n", 0o600)
	why := "can't read " + h.Path(configFile) + ": it isn't UTF-8 text (byte 0xff on line 1)"
	for _, args := range [][]string{{"tvs"}, {"tvs", "--json"}, {"speakers", "--json"}} {
		h.Rimokon(args...).Want(2, "", "rimokon: "+why+"\n")
	}
}

func TestLists_WhatWasLearnedIsUnderTheConfig(t *testing.T) {
	h := newHome(t)
	h.write("[tv.living]\nkind = 'lg'\nhost = '127.0.0.20'\n",
		ptr(`RIMOKON_TV_living="lg 127.0.0.77 mac=aa:bb:cc:dd:ee:ff"`+"\n"+`RIMOKON_TV_den="dlna 127.0.0.50"`+"\nRIMOKON_TV=den\n"))
	h.Rimokon("tvs").Want(0, "  living         lg         127.0.0.20       mac=aa:bb:cc:dd:ee:ff\n"+
		"* den            dlna       127.0.0.50\n", "")
}
