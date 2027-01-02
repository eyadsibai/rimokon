package roku

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/device"
)

func TestInventory(t *testing.T) {
	const netflix = `<active-app><app id="12" type="appl" version="1">Netflix</app></active-app>`
	for _, tc := range []struct {
		name, info, app, mac string
		want                 device.Inventory
	}{
		{"an app", playerInfo, netflix, "aa:bb:cc:dd:ee:ff", device.Inventory{Reachable: true, Power: "on", App: "12"}},
		{"its home screen", playerInfo, `<active-app><app>Roku</app></active-app>`, "", device.Inventory{Reachable: true, Power: "on", App: "home"}},
		{"its apps aren't told", playerInfo, "", "", device.Inventory{Reachable: true, Power: "on"}},
		{"in standby", strings.Replace(playerInfo, "PowerOn", "Ready", 1), netflix, "", device.Inventory{Reachable: true, Power: "standby"}},
		{"another Roku", playerInfo, netflix, "aa:bb:cc:dd:ee:00", device.Inventory{}},
		{"no Roku", `<html></html>`, netflix, "", device.Inventory{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := testDriver(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method != http.MethodGet:
					t.Errorf("it asked for %s %s", r.Method, r.URL.Path)
				case r.URL.Path == "/query/device-info":
					w.Write([]byte(tc.info))
				case tc.app == "":
					w.WriteHeader(http.StatusForbidden)
				default:
					w.Write([]byte(tc.app))
				}
			}, map[string]string{"mac": tc.mac})
			if got := d.Inventory(context.Background(), d.cfg); got != tc.want {
				t.Errorf("%+v, want %+v", got, tc.want)
			}
		})
	}
}
