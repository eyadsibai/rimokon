package dbus

import "context"

// Notice has the desktop show a notice of Rimokon's. An error means that this desktop shows none.
func Notice(ctx context.Context, title, text string) error {
	bus, err := Session()
	if err != nil {
		return err
	}
	defer bus.Close()
	const name, path = "org.freedesktop.Notifications", ObjectPath("/org/freedesktop/Notifications")
	_, err = bus.Call(ctx, name, path, name, "Notify", "susssasa{sv}i", "Rimokon", uint32(0), "", title, text, []string{}, map[string]Variant{}, int32(-1))
	return err
}
