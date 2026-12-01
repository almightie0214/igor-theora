package main

import "testing"

func TestConfigOutsideReadReload(t *testing.T) {
	testHome(t)
	r, _ := settingsFile(t)
	for _, data := range []struct {
		json string
		off  bool
	}{
		{`{}`, false},
		{`{"tools":{"outside_read_off":true}}`, true},
		{`{"tools":{"outside_read_off":false}}`, false},
	} {
		putSettings(t, r, data.json)
		settings, _, err := r.reload(t.Context())
		if err != nil || settings.OutsideReadOff != data.off {
			t.Fatalf("%s: outside_read_off=%t err=%v", data.json, settings.OutsideReadOff, err)
		}
	}
}
