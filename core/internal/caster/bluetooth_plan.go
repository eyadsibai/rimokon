package caster

import (
	"cmp"
	goruntime "runtime"

	"github.com/eyadsibai/rimokon/core/internal/device"
	"github.com/eyadsibai/rimokon/core/internal/planning"
	"github.com/eyadsibai/rimokon/core/internal/shared/config"
)

// bluetoothPlan describes this computer's sound over Bluetooth (bluetoothAsked). Whether this computer has
// Bluetooth and the device is near, is only looked at during execution.
func bluetoothPlan(snapshot config.DispatchSettings, tv *config.Dict, selection string, args []string) (planning.Plan, int) {
	plan := planning.New("cast")
	name, err := BluetoothName(args)
	if err != nil {
		plan.Refuse("use rimokon cast --plan --audio desktop --bluetooth, and one name after it or none")
		return plan, 2
	}
	if goruntime.GOOS != "linux" {
		plan.Refuse("sound over Bluetooth works on Linux only")
		return plan, 1
	}
	plan.Incomplete("Bluetooth and the device are only looked for at execution")
	if name != "" && (tv == nil || device.About(tv.Value("kind")).BluetoothScreen == "") {
		plan.Targets = append(plan.Targets, planning.Target{Role: "bluetooth", Kind: "bluetooth", Selection: "explicit", AddressSource: "bluetooth",
			Capability: "unknown", Mode: byBluetooth, Reason: "this computer's sound goes to the named device"})
		return plan, 0
	}
	if tv == nil {
		plan.Refuse("no TV is set up; give the name that Bluetooth shows for the speaker or TV")
		return plan, 1
	}
	kind := cmp.Or(tv.Value("kind"), config.DefaultKind)
	t := planning.TVTarget(snapshot, tv, selection, kind)
	screen := device.About(kind).BluetoothScreen
	if screen == "" {
		t.Capability, t.Mode, t.Reason = "unsupported", "skipped", "this TV has no screen of its own for sound over Bluetooth"
		plan.Targets = append(plan.Targets, t)
		plan.Refuse(t.Reason + "; put it into pairing mode, and give the name that Bluetooth shows for it")
		return plan, 2
	}
	if name == "" && remoteReceiver(tv.Value("name"), tv.Value("host")) {
		t.Capability, t.Mode, t.Reason = "unsupported", "skipped", "this TV uses a remote route, and Bluetooth only reaches what's near this computer"
		plan.Targets = append(plan.Targets, t)
		plan.Refuse(t.Reason + ". If the TV is near, give its Bluetooth name too")
		return plan, 1
	}
	t.Capability, t.Mode, t.Reason = "supported", byBluetooth, "the TV opens "+screen+", and this computer's sound goes there"
	plan.Targets = append(plan.Targets, t)
	return plan, 0
}
