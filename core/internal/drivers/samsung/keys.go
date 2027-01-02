package samsung

import "strings"

// aliases maps the bar remote's keys to Samsung's names. Samsung lists Info (457) but its effect on a
// Tizen TV is unverified. The Smart Remote lacks Info. Samsung says Select shows a broadcast's details
// (#305).
var aliases = map[string]string{
	"BACK": "RETURN", "OK": "ENTER", "SELECT": "ENTER",
	"VOLUMEUP": "VOLUP", "VOLUMEDOWN": "VOLDOWN", "CHANNELUP": "CHUP", "CHANNELDOWN": "CHDOWN",
	"INPUT": "SOURCE", "FASTFORWARD": "FF", "REW": "REWIND", "BLUE": "CYAN",
}

// keyCode is a key from the shared vocabulary, in any case, as Samsung's KEY_ code; a
// KEY_ code passes through (upper-cased).
func keyCode(name string) string {
	k := strings.ToUpper(name)
	if strings.HasPrefix(k, "KEY_") {
		return k
	}
	if a, ok := aliases[k]; ok {
		k = a
	}
	return "KEY_" + k
}
