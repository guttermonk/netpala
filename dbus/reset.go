package dbus

import (
	"fmt"
	"strings"
	"time"

	"netpala/common"
	"netpala/network"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/godbus/dbus/v5"
)

// radioCycleGap is how long the radio stays off in between.
//
// Switching WirelessEnabled back on in the same breath is a no-op as far as
// NetworkManager is concerned -- it has not finished taking the device down, so
// there is nothing to bring back up. Long enough for the device to actually
// reach UNAVAILABLE, short enough that the pane does not look stuck.
const radioCycleGap = 1500 * time.Millisecond

// What a reset did, so the message afterwards can say which.
const (
	// ResetKick is the usual one: drop the activation, put autoconnect back,
	// and rescan.
	ResetKick = iota
	// ResetRadio is the escalation for a device that is not usable at all.
	ResetRadio
)

// ResetDeviceCmd puts a wireless device back to a state it can connect from.
//
// This is the deliberate version of the thing people do by hand when a radio
// will not come back -- toggling it off and on, or going through nmtui until
// something moves. Both of those work by accident when they work at all: a
// radio toggle re-runs the same autoconnect decision and lands on the same
// access point, which is why an adapter stuck against one bad AP stays stuck
// however many times it is toggled.
//
// What is actually needed depends on how far down the device is, so the state
// picks the route. A device that is UNAVAILABLE has no activation to drop and
// nothing to scan with -- the radio itself is off, rfkilled, or the driver has
// gone away -- and only a radio cycle will do. Anything else gets the cheaper
// and less disruptive route.
func ResetDeviceCmd(conn *dbus.Conn, devicePath dbus.ObjectPath, iface string, state int) tea.Cmd {
	if resetRoute(state) == ResetRadio {
		return func() tea.Msg { return cycleRadio(conn, iface) }
	}
	return func() tea.Msg { return kickDevice(conn, devicePath, iface) }
}

// resetRoute picks the reset a device in this state needs.
//
// Only UNAVAILABLE takes the radio cycle. FAILED and DISCONNECTED look like
// the states that most need one, and are exactly the ones that do not: the
// device is there and working, it just has nothing up, so a cycle costs several
// seconds to arrive somewhere the cheap route reaches immediately. UNKNOWN and
// UNMANAGED are left on the cheap route too -- a cycle cannot help a device
// NetworkManager is not driving, and switching the radio off under one that
// something else owns is not netpala's to do.
func resetRoute(state int) int {
	if state == common.DeviceStateUnavailable {
		return ResetRadio
	}
	return ResetKick
}

// kickDevice drops whatever the device is doing and puts the connection back.
func kickDevice(conn *dbus.Conn, devicePath dbus.ObjectPath, iface string) tea.Msg {
	// Which profile to bring back, read before anything is torn down. Once the
	// device is disconnected there is nothing left on it to ask.
	profile := profileToRestore(conn, devicePath)

	devObj := conn.Object(network.NMDest, devicePath)

	// Best effort. A device that is already DISCONNECTED or FAILED answers
	// NotActive, which is the state this is trying to reach rather than a
	// problem -- resetting an adapter that has given up is the main reason to
	// press the key at all. Any other error is worth surfacing.
	if call := devObj.Call(network.DevIF+".Disconnect", 0); call.Err != nil && !isNotActive(call.Err) {
		return common.ErrMsg{Err: fmt.Errorf("failed to disconnect %s: %w", iface, call.Err)}
	}

	// Disconnect does not only disconnect: NetworkManager reads it as "and stop
	// bringing things up on this device by yourself", and clears the device's
	// Autoconnect property to make that stick. Left alone, the radio would sit
	// there for the rest of the session never reconnecting on its own -- the
	// key meant to fix the connection would be the thing that broke it.
	if err := setDeviceAutoconnect(conn, devicePath, true); err != nil {
		return common.ErrMsg{Err: err}
	}

	// Putting the property back is not enough to get the connection back, which
	// is worth stating because it is the obvious assumption and it is wrong.
	// Measured against NetworkManager 1.56: after Disconnect and a restore, the
	// device sits in DISCONNECTED with Autoconnect true and stays there -- the
	// property is a permission, not a trigger, and the explicit disconnect also
	// leaves the profile blocked for autoconnect on its own account. Something
	// has to ask, so this asks.
	reconnecting := false
	if profile != "" {
		nm := conn.Object(network.NMDest, dbus.ObjectPath(network.NMPath))
		call := nm.Call("org.freedesktop.NetworkManager.ActivateConnection", 0,
			profile, devicePath, dbus.ObjectPath("/"))
		reconnecting = call.Err == nil
	}

	// A stale access point list is half of why a reset is needed -- the profile
	// is there, the AP it remembers is not, and nothing looks wrong.
	return resetFinished(conn, iface, ResetKick, reconnecting)
}

// profileToRestore is the saved profile a reset should bring back up.
//
// The live one if there is one, which is the unambiguous answer and covers
// resetting a connection that is up but not working. A device that has already
// failed or been dropped has no active connection to read, and that is the case
// the key exists for, so it falls back to the profile NetworkManager itself
// would reach for next: the most recently used one among those available on
// this device. Returns "" when the device has nothing to go back to, which is
// not an error -- a radio with no saved networks is simply left scanning.
func profileToRestore(conn *dbus.Conn, devicePath dbus.ObjectPath) dbus.ObjectPath {
	devObj := conn.Object(network.NMDest, devicePath)

	if v, err := devObj.GetProperty(network.DevIF + ".ActiveConnection"); err == nil {
		if acPath, ok := v.Value().(dbus.ObjectPath); ok && acPath != "/" && acPath != "" {
			acObj := conn.Object(network.NMDest, acPath)
			if p, err := acObj.GetProperty(network.ActiveConnProp); err == nil {
				if profile, ok := p.Value().(dbus.ObjectPath); ok && profile != "/" && profile != "" {
					return profile
				}
			}
		}
	}

	v, err := devObj.GetProperty(network.DevIF + ".AvailableConnections")
	if err != nil {
		return ""
	}
	available, _ := v.Value().([]dbus.ObjectPath)

	var best dbus.ObjectPath
	var bestStamp uint64
	for _, path := range available {
		var settings map[string]map[string]dbus.Variant
		call := conn.Object(network.NMDest, path).Call(
			"org.freedesktop.NetworkManager.Settings.Connection.GetSettings", 0)
		if call.Err != nil || call.Store(&settings) != nil {
			continue
		}
		sec := settings["connection"]
		// A profile the user has switched autoconnect off for is not one to
		// bring back without being asked: they said not to, and a reset is not
		// the place to overrule it.
		if auto, ok := sec["autoconnect"]; ok {
			if on, ok := auto.Value().(bool); ok && !on {
				continue
			}
		}
		stamp, _ := sec["timestamp"].Value().(uint64)
		// A profile that has never been used has no timestamp. Ordering is by
		// "most recently worked", so a zero only wins if nothing else is there.
		if best == "" || stamp > bestStamp {
			best, bestStamp = path, stamp
		}
	}
	return best
}

// cycleRadio switches the radio off and back on, for a device that is not
// usable enough to do anything else with.
func cycleRadio(conn *dbus.Conn, iface string) tea.Msg {
	if err := setWirelessEnabled(conn, false); err != nil {
		return common.ErrMsg{Err: err}
	}

	// Sleeping rather than scheduling the second half as a tick: a command runs
	// in its own goroutine, so this blocks nothing the user can see, and
	// keeping both halves in one function is what guarantees the radio is not
	// left switched off. Split across two messages, anything that went wrong in
	// between -- an error returned, the program quit -- would leave it that way.
	time.Sleep(radioCycleGap)

	if err := setWirelessEnabled(conn, true); err != nil {
		return common.ErrMsg{Err: err}
	}
	// Bringing the radio back up is a device appearing from nothing rather than
	// an explicit disconnect, so NetworkManager runs autoconnect for it by
	// itself -- there is no blocked profile to work around, and nothing for
	// this to ask for.
	return resetFinished(conn, iface, ResetRadio, true)
}

// resetFinished asks for a scan and reports what was done.
func resetFinished(conn *dbus.Conn, iface string, action int, reconnecting bool) tea.Msg {
	return tea.BatchMsg([]tea.Cmd{
		RequestScan(conn),
		func() tea.Msg {
			return common.DeviceResetMsg{Iface: iface, Action: action, Reconnecting: reconnecting}
		},
	})
}

// setDeviceAutoconnect writes the device's Autoconnect property.
func setDeviceAutoconnect(conn *dbus.Conn, devicePath dbus.ObjectPath, enable bool) error {
	call := conn.Object(network.NMDest, devicePath).Call(
		network.PropsIF+".Set", 0,
		network.DevIF, "Autoconnect", dbus.MakeVariant(enable),
	)
	if call.Err != nil {
		return fmt.Errorf("failed to set device Autoconnect: %w", call.Err)
	}
	return nil
}

// setWirelessEnabled writes the manager's master radio switch.
func setWirelessEnabled(conn *dbus.Conn, enable bool) error {
	call := conn.Object(network.NMDest, dbus.ObjectPath(network.NMPath)).Call(
		network.PropsIF+".Set", 0,
		network.NMDest, "WirelessEnabled", dbus.MakeVariant(enable),
	)
	if call.Err != nil {
		return fmt.Errorf("failed to set WirelessEnabled property: %w", call.Err)
	}
	return nil
}

// isNotActive reports NetworkManager's "there was nothing to disconnect".
//
// Matched on the D-Bus error name rather than the message, which is translated.
func isNotActive(err error) bool {
	var dbusErr dbus.Error
	if e, ok := err.(dbus.Error); ok {
		dbusErr = e
	} else {
		return false
	}
	return strings.HasSuffix(dbusErr.Name, ".Device.NotActive")
}

// ResetText is what the user is shown after a reset.
//
// The key does two rather different things depending on how far down the device
// was, and neither is visible from the pane once it has finished -- a
// successful reset looks exactly like nothing having happened. Compare
// MacRevertedText.
func ResetText(msg common.DeviceResetMsg) string {
	iface := msg.Iface
	if iface == "" {
		iface = "the device"
	}
	if msg.Action == ResetRadio {
		return fmt.Sprintf("%s was unavailable - cycled the radio and rescanned", iface)
	}
	if !msg.Reconnecting {
		// Said rather than left to be discovered. The device is usable again
		// and scanning, but there was no saved profile to put back on it, so
		// nothing is coming up on its own and the user has to pick one.
		return fmt.Sprintf("%s reset and rescanned - no saved network to reconnect to", iface)
	}
	return fmt.Sprintf("%s reset - autoconnect restored, reconnecting", iface)
}
