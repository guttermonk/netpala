package config

import (
	"netpala/common"
	"testing"
)

// paneOffers reports whether a pane's help popup lists the given action.
func paneOffers(pane int, help string) bool {
	cfg := DefaultConfig()
	for _, b := range NewAppKeyMap(&cfg).PaneActions(pane) {
		if b.Help().Desc == help {
			return true
		}
	}
	return false
}

// Reset acts on hardware rather than on a row, so it belongs to the Device
// pane and nowhere else -- a key that quietly kicked the adapter while the
// cursor was on a saved profile would be worse than one that is not there.
func TestResetIsOfferedOnTheDevicePaneAlone(t *testing.T) {
	if !paneOffers(common.PaneDevice, "Reset") {
		t.Error("Device pane does not offer Reset; the help popup is the only place it is written down")
	}
	for _, pane := range []int{
		common.PaneKnown, common.PaneScanned, common.PaneVPN, common.PaneSecurity,
	} {
		if paneOffers(pane, "Reset") {
			t.Errorf("pane %d offers Reset, which does nothing there", pane)
		}
	}
}

// The key must not collide with one that already does something, or the older
// binding wins and Reset silently never fires.
func TestResetDoesNotCollideWithAnExistingKey(t *testing.T) {
	kb := DefaultKeyBindings()

	taken := map[string]string{}
	for name, binding := range map[string]KeyBinding{
		"up": kb.Up, "down": kb.Down, "next_pane": kb.NextPane, "prev_pane": kb.PrevPane,
		"select": kb.Select, "remove": kb.Remove, "scan": kb.Scan,
		"toggle_autoconnect": kb.ToggleAutoConnect, "toggle_hidden": kb.ToggleHidden,
		"set_dns": kb.SetDns, "set_mac": kb.SetMac, "edit": kb.Edit,
		"import_vpn": kb.ImportVpn, "help": kb.Help, "quit": kb.Quit, "cancel": kb.Cancel,
	} {
		for _, k := range binding.Keys {
			taken[k] = name
		}
	}

	if len(kb.ResetDevice.Keys) == 0 {
		t.Fatal("reset_device has no default key")
	}
	for _, k := range kb.ResetDevice.Keys {
		if other, clash := taken[k]; clash {
			t.Errorf("reset_device is bound to %q, which %s already uses", k, other)
		}
	}
}

// Every config written before this binding existed has no [keybindings.reset_device]
// table. Without the merge the key would be bound to nothing at all, and the
// feature would appear to be missing for exactly the people already using
// netpala rather than for new ones.
func TestAConfigWithoutResetDeviceGetsTheDefault(t *testing.T) {
	merged := mergeWithDefaults(Config{})

	want := DefaultKeyBindings().ResetDevice
	if len(merged.KeyBindings.ResetDevice.Keys) != len(want.Keys) {
		t.Fatalf("ResetDevice.Keys = %v, want %v", merged.KeyBindings.ResetDevice.Keys, want.Keys)
	}
	for i, k := range want.Keys {
		if merged.KeyBindings.ResetDevice.Keys[i] != k {
			t.Errorf("ResetDevice.Keys[%d] = %q, want %q", i, merged.KeyBindings.ResetDevice.Keys[i], k)
		}
	}
	if merged.KeyBindings.ResetDevice.Help != want.Help {
		t.Errorf("ResetDevice.Help = %q, want %q", merged.KeyBindings.ResetDevice.Help, want.Help)
	}
}

// A config that names its own key keeps it. The merge fills gaps; it does not
// overwrite a choice.
func TestAConfiguredResetKeyIsKept(t *testing.T) {
	merged := mergeWithDefaults(Config{
		KeyBindings: KeyBindings{ResetDevice: KeyBinding{Keys: []string{"ctrl+r"}, Help: "Kick"}},
	})

	if got := merged.KeyBindings.ResetDevice.Keys; len(got) != 1 || got[0] != "ctrl+r" {
		t.Errorf("ResetDevice.Keys = %v, want the configured [ctrl+r]", got)
	}
	if got := merged.KeyBindings.ResetDevice.Help; got != "Kick" {
		t.Errorf("ResetDevice.Help = %q, want the configured %q", got, "Kick")
	}
}
