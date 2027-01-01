package dbus

import (
	"netpala/common"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"
)

// The expensive route is reserved for the one state that needs it. FAILED and
// DISCONNECTED look like the states that most want a radio cycle and are
// exactly the ones that do not -- the device is working, it just has nothing up.
func TestOnlyAnUnavailableDeviceCyclesTheRadio(t *testing.T) {
	for state, want := range map[int]int{
		common.DeviceStateUnavailable:  ResetRadio,
		common.DeviceStateFailed:       ResetKick,
		common.DeviceStateDisconnected: ResetKick,
		common.DeviceStateConnected:    ResetKick,
		common.DeviceStateConnecting:   ResetKick,
		common.DeviceStateUnmanaged:    ResetKick,
		common.DeviceStateUnknown:      ResetKick,
	} {
		if got := resetRoute(state); got != want {
			t.Errorf("resetRoute(%s) = %d, want %d",
				common.DeviceStateLabel(state), got, want)
		}
	}
}

// "There was nothing to disconnect" is the state a reset is trying to reach,
// not a failure to report -- resetting an adapter that has already given up is
// the main reason to press the key.
func TestNotActiveIsRecognisedAndNothingElseIs(t *testing.T) {
	notActive := dbus.Error{
		Name: "org.freedesktop.NetworkManager.Device.NotActive",
		Body: []any{"This device is not active"},
	}
	if !isNotActive(notActive) {
		t.Error("NotActive was not recognised")
	}

	for name, err := range map[string]error{
		"another NetworkManager error": dbus.Error{
			Name: "org.freedesktop.NetworkManager.PermissionDenied",
		},
		// The suffix match must not catch a different interface's NotActive.
		"NotActive on something else": dbus.Error{
			Name: "org.example.Thing.NotActive",
		},
		"not a D-Bus error at all": errNotDBus{},
	} {
		if isNotActive(err) {
			t.Errorf("%s was read as NotActive", name)
		}
	}
}

type errNotDBus struct{}

func (errNotDBus) Error() string { return "something else went wrong" }

// A reset that worked is indistinguishable from a keypress that did nothing, so
// the message has to say which route ran and what it touched.
func TestTheResetMessageSaysWhatItDid(t *testing.T) {
	kick := ResetText(common.DeviceResetMsg{Iface: "wlp192s0", Action: ResetKick, Reconnecting: true})
	radio := ResetText(common.DeviceResetMsg{Iface: "wlp192s0", Action: ResetRadio, Reconnecting: true})
	idle := ResetText(common.DeviceResetMsg{Iface: "wlp192s0", Action: ResetKick})

	for name, got := range map[string]string{"kick": kick, "radio": radio, "idle": idle} {
		if !strings.Contains(got, "wlp192s0") {
			t.Errorf("%s message %q does not name the device", name, got)
		}
	}
	if kick == radio || kick == idle {
		t.Error("different outcomes produce the same message")
	}
	if !strings.Contains(radio, "radio") {
		t.Errorf("%q does not mention the radio", radio)
	}
}

// The one thing a reset must never do quietly is leave the radio sitting there
// with nothing coming up. Restoring autoconnect is not a trigger -- measured
// against NetworkManager 1.56, a disconnected device with Autoconnect true
// stays disconnected -- so when the reset has nothing to reactivate, the
// message has to say so or the user waits for a reconnect that is not coming.
func TestAResetThatReconnectsNothingSaysSo(t *testing.T) {
	idle := ResetText(common.DeviceResetMsg{Iface: "wlp192s0", Action: ResetKick})

	if !strings.Contains(idle, "no saved network") {
		t.Errorf("%q does not say nothing is being reconnected", idle)
	}
	if strings.Contains(idle, "reconnecting") {
		t.Errorf("%q claims a reconnect that is not happening", idle)
	}

	// And the ordinary case does claim it, or the message is useless.
	kick := ResetText(common.DeviceResetMsg{Iface: "wlp192s0", Action: ResetKick, Reconnecting: true})
	if !strings.Contains(kick, "reconnecting") {
		t.Errorf("%q does not say the connection is coming back", kick)
	}
}
