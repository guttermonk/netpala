package dbus

import (
	"netpala/common"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/godbus/dbus/v5"
)

const testDevice = dbus.ObjectPath("/org/freedesktop/NetworkManager/Devices/2")

func stateChanged(newState, oldState, reason uint32) *dbus.Signal {
	return &dbus.Signal{
		Name: "org.freedesktop.NetworkManager.Device.StateChanged",
		Path: testDevice,
		Body: []any{newState, oldState, reason},
	}
}

// The reason only exists on the signal, so it has to be taken off the body as
// it passes. Reading State back afterwards gives "failed" and nothing else.
func TestAFailedStateChangeCarriesItsReason(t *testing.T) {
	// The supplicant timeout and the missing-agent failure that follows it:
	// the two halves of an association that succeeded at L2 and then stalled.
	for _, reason := range []uint32{
		common.DeviceReasonSupplicantTimeout,
		common.DeviceReasonNoSecrets,
	} {
		cmds := signalRefresh(nil, stateChanged(120, 60, reason))

		// Three refreshes plus the failure. They are counted rather than run:
		// the refreshes read NetworkManager and there is no bus in a test.
		if len(cmds) != 4 {
			t.Fatalf("reason %d produced %d commands, want the three refreshes plus the failure",
				reason, len(cmds))
		}
		msg, ok := cmds[3]().(common.DeviceFailedMsg)
		if !ok {
			t.Fatalf("got %T, want a DeviceFailedMsg", cmds[3]())
		}
		if msg.Reason != reason {
			t.Errorf("Reason = %d, want %d", msg.Reason, reason)
		}
		if msg.DevicePath != testDevice {
			t.Errorf("DevicePath = %q, want the device that emitted it, %q", msg.DevicePath, testDevice)
		}
	}
}

// Every connect walks through half a dozen states, most carrying a reason that
// means nothing on its own. Reporting those would bury the one that matters.
func TestOnlyTheTransitionIntoFailedIsReported(t *testing.T) {
	for name, state := range map[string]uint32{
		"activated":    100,
		"need auth":    60,
		"disconnected": 30,
		"unavailable":  20,
		"deactivating": 110,
	} {
		t.Run(name, func(t *testing.T) {
			// Still refreshed -- this is the branch the failure is carved out
			// of, and it must not swallow the rest.
			if got := len(signalRefresh(nil, stateChanged(state, 100, 39))); got != 3 {
				t.Errorf("%d commands, want the three refreshes and no failure", got)
			}
		})
	}
}

// A body that is not the shape StateChanged promises must not be read as one.
func TestAMalformedStateChangeIsNotReadAsAFailure(t *testing.T) {
	for name, sig := range map[string]*dbus.Signal{
		"no body": {
			Name: "org.freedesktop.NetworkManager.Device.StateChanged",
			Path: testDevice,
		},
		"truncated body": {
			Name: "org.freedesktop.NetworkManager.Device.StateChanged",
			Path: testDevice,
			Body: []any{uint32(120), uint32(60)},
		},
		"state of the wrong type": {
			Name: "org.freedesktop.NetworkManager.Device.StateChanged",
			Path: testDevice,
			Body: []any{"120", uint32(60), uint32(11)},
		},
		"reason of the wrong type": {
			Name: "org.freedesktop.NetworkManager.Device.StateChanged",
			Path: testDevice,
			Body: []any{uint32(120), uint32(60), "11"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			// Falls through to the refreshes rather than inventing a reason.
			if got := len(signalRefresh(nil, sig)); got != 3 {
				t.Errorf("%d commands, want the three refreshes", got)
			}
		})
	}
}

// And the listener still arms exactly one reader for it.
func TestAFailedStateChangeArmsOneReader(t *testing.T) {
	ch := make(chan *dbus.Signal, 4)
	for range 4 {
		ch <- stateChanged(120, 60, common.DeviceReasonNoSecrets)
	}

	msg := WaitForDBusSignal(nil, ch)()
	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		t.Fatalf("got %T, want a tea.BatchMsg", msg)
	}
	if len(batch) != 5 {
		t.Fatalf("batch has %d commands, want the re-arm plus three refreshes plus the failure", len(batch))
	}
	if len(ch) != 3 {
		t.Errorf("%d signals left of 4; one call consumed %d", len(ch), 4-len(ch))
	}
	if _, ok := batch[4]().(common.DeviceFailedMsg); !ok {
		t.Errorf("batch[4] produced %T, want the DeviceFailedMsg", batch[4]())
	}
}
