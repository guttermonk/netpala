package main

import (
	"netpala/common"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	godbus "github.com/godbus/dbus/v5"
)

func resetKey() tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}} }

// deviceModel builds a model sitting on the Device pane with one radio.
func deviceModel(state int) NetpalaData {
	m := linkModel(false, nil)
	m.DeviceData = []common.Device{{
		Path: godbus.ObjectPath("/dev/0"), Name: "wlp192s0", Powered: true, State: state,
	}}
	m.selectedBox = common.PaneDevice
	m.SelectedEntry = 0
	return safeListener(m)
}

// The command is never run: it talks to D-Bus and there is none in a test.
func TestResetActsOnTheDevicePane(t *testing.T) {
	_, cmd := deviceModel(common.DeviceStateFailed).Update(resetKey())

	if cmd == nil {
		t.Error("pressing reset on the Device pane did nothing")
	}
}

// Reset acts on hardware, not on the row under the cursor. Kicking the adapter
// because the cursor happened to be on a saved profile would be worse than the
// key not existing.
func TestResetDoesNothingOnTheOtherPanes(t *testing.T) {
	for name, pane := range map[string]int{
		"known":    common.PaneKnown,
		"scanned":  common.PaneScanned,
		"vpn":      common.PaneVPN,
		"security": common.PaneSecurity,
	} {
		t.Run(name, func(t *testing.T) {
			m := deviceModel(common.DeviceStateFailed)
			m.selectedBox = pane
			m.SelectedEntry = 0

			if _, cmd := m.Update(resetKey()); cmd != nil {
				t.Errorf("reset issued a command from the %s pane", name)
			}
		})
	}
}

// With no radio there is nothing to reset, and DeviceData[0] would panic.
func TestResetWithNoDeviceIsIgnored(t *testing.T) {
	m := deviceModel(common.DeviceStateFailed)
	m.DeviceData = nil

	if _, cmd := m.Update(resetKey()); cmd != nil {
		t.Error("reset issued a command with no device to act on")
	}
}

// The failure alert names a device, so it can only be raised for one netpala is
// showing. Every device on the machine emits StateChanged -- a p2p device and
// an ethernet port reach the same handler -- and a warning about hardware that
// is not on screen is noise the user cannot act on.
func TestOnlyAFailureOnAShownDeviceIsAnnounced(t *testing.T) {
	m := deviceModel(common.DeviceStateFailed)

	_, cmd := m.Update(common.DeviceFailedMsg{
		DevicePath: godbus.ObjectPath("/dev/0"),
		Reason:     common.DeviceReasonSupplicantTimeout,
	})
	if cmd == nil {
		t.Error("a failure on the shown radio raised no alert")
	}

	_, cmd = m.Update(common.DeviceFailedMsg{
		DevicePath: godbus.ObjectPath("/dev/p2p"),
		Reason:     common.DeviceReasonSupplicantTimeout,
	})
	if cmd != nil {
		t.Error("a failure on a device netpala does not show raised an alert")
	}
}
