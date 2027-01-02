package cli

import (
	"fmt"
	"io"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/drivers/samsung"
	"github.com/eyadsibai/rimokon/core/internal/mqtt"
	simsamsung "github.com/eyadsibai/rimokon/core/internal/sim/samsung"
)

// Home Assistant's mute switch goes by what the TV says, and a reading that's missing makes it unavailable. So the TV is
// asked each time. That needs no remote connection, which would be a new one every half minute (#759).
func TestMQTTASamsungSaysWhetherItsMuted(t *testing.T) {
	tv, err := simsamsung.Start(simsamsung.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer tv.Close()
	sandbox(t, fmt.Sprintf("[tv.den]\nkind='samsung'\nhost='%s'\n", tv.Host()))
	driver := samsung.New(device.Config{Kind: "samsung", Name: "den", Host: tv.Host()}).(*samsung.Driver)
	if _, err := driver.Pair(t.Context(), io.Discard); err != nil {
		t.Fatal(err)
	}
	targets, err := mqttTargets(mqtt.Profile{Export: []mqtt.Export{{Kind: "tv", Name: "den"}}})
	if err != nil {
		t.Fatal(err)
	}
	den := targets[0].Device
	for _, says := range []string{"OFF", "ON", "OFF"} {
		if err := den.Set(t.Context(), "mute", says); err != nil {
			t.Fatal(err)
		}
		before := len(tv.State().Clients)
		if got := den.Observe(t.Context()); got["mute"] != says || got["volume"] != "15" || got["power"] != "ON" {
			t.Errorf("after mute %s the TV says %v", says, got)
		}
		if opened := len(tv.State().Clients) - before; opened != 0 {
			t.Errorf("the TV was opened %d times to be asked", opened)
		}
	}
}
