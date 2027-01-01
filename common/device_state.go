package common

import "fmt"

// Device connection states shown in the State column.
//
// NetworkManager reports thirteen NM_DEVICE_STATE values; these collapse them
// to the distinctions a user actually needs. The negative values all mean "not
// connected" and differ only in why, so anything testing for "is it up?" can
// compare against DeviceStateConnected.
const (
	DeviceStateUnknown      = -5
	DeviceStateUnmanaged    = -4
	DeviceStateUnavailable  = -3 // exists but unusable: radio off, no carrier, rfkill
	DeviceStateFailed       = -2
	DeviceStateDisconnected = -1
	DeviceStateConnecting   = 0
	DeviceStateConnected    = 1
)

// NM_DEVICE_STATE_REASON values worth naming.
//
// NetworkManager defines close to eighty, most of them about modems, PPP,
// bonding or InfiniBand -- hardware netpala does not show. Only the ones a
// wireless device can actually report are listed; anything else falls through
// to the numeric form, which is still enough to look up.
const (
	DeviceReasonNone                   = 0
	DeviceReasonUnknown                = 1
	DeviceReasonConfigFailed           = 4
	DeviceReasonIPConfigUnavailable    = 5
	DeviceReasonIPConfigExpired        = 6
	DeviceReasonNoSecrets              = 7
	DeviceReasonSupplicantDisconnect   = 8
	DeviceReasonSupplicantConfigFailed = 9
	DeviceReasonSupplicantFailed       = 10
	DeviceReasonSupplicantTimeout      = 11
	DeviceReasonDHCPStartFailed        = 15
	DeviceReasonDHCPError              = 16
	DeviceReasonDHCPFailed             = 17
	DeviceReasonRemoved                = 36
	DeviceReasonSleeping               = 37
	DeviceReasonConnectionRemoved      = 38
	DeviceReasonUserRequested          = 39
	DeviceReasonCarrier                = 40
	DeviceReasonDependencyFailed       = 50
	DeviceReasonSSIDNotFound           = 53
	DeviceReasonSecondaryFailed        = 54
	DeviceReasonIPAddressDuplicate     = 64
	DeviceReasonIPMethodUnsupported    = 65
)

// DeviceStateReasonLabel is why a device ended up where it did, in words.
//
// NetworkManager carries this in every StateChanged signal and it is the only
// place the distinction exists: "failed" in the State column covers a wrong
// password, an access point that vanished, a DHCP server that never answered
// and a supplicant that hung, which call for four different responses. Without
// it the only way to tell them apart is journalctl.
//
// An empty string means the signal gave no reason, which is not the same as an
// unrecognised one -- the caller has nothing to add in that case and should say
// nothing rather than "reason 0".
func DeviceStateReasonLabel(reason uint32) string {
	switch reason {
	case DeviceReasonNone, DeviceReasonUnknown:
		return ""
	case DeviceReasonConfigFailed:
		return "configuration failed"
	case DeviceReasonIPConfigUnavailable:
		return "no IP configuration available"
	case DeviceReasonIPConfigExpired:
		return "IP configuration expired"
	case DeviceReasonNoSecrets:
		// The wording points at the mechanism rather than at the password,
		// because a profile with a perfectly good stored key reports this too:
		// after an association timeout NetworkManager asks for a *new* secret,
		// which deliberately bypasses the stored one and needs a registered
		// agent to answer. Saying "wrong password" there would send the user
		// off to retype a key that was never the problem.
		return "no secrets - nothing answered the password request"
	case DeviceReasonSupplicantDisconnect:
		return "supplicant disconnected"
	case DeviceReasonSupplicantConfigFailed:
		return "supplicant rejected the profile"
	case DeviceReasonSupplicantFailed:
		return "supplicant failed"
	case DeviceReasonSupplicantTimeout:
		return "supplicant timed out associating"
	case DeviceReasonDHCPStartFailed:
		return "DHCP client would not start"
	case DeviceReasonDHCPError:
		return "DHCP error"
	case DeviceReasonDHCPFailed:
		return "DHCP failed"
	case DeviceReasonRemoved:
		return "device removed"
	case DeviceReasonSleeping:
		return "system went to sleep"
	case DeviceReasonConnectionRemoved:
		return "the profile was deleted"
	case DeviceReasonUserRequested:
		return "disconnected on request"
	case DeviceReasonCarrier:
		return "carrier lost"
	case DeviceReasonDependencyFailed:
		return "a dependency failed"
	case DeviceReasonSSIDNotFound:
		return "SSID not found"
	case DeviceReasonSecondaryFailed:
		return "a secondary connection failed"
	case DeviceReasonIPAddressDuplicate:
		return "IP address already in use"
	case DeviceReasonIPMethodUnsupported:
		return "unsupported IP method"
	}
	return fmt.Sprintf("reason %d", reason)
}

// DeviceFailedText is what the user is shown when an activation fails.
//
// Kept here beside the labels it composes rather than built at the call site,
// so the wording is testable: being told why is the entire point of this path,
// and a message that named the wrong thing would be the same bug in a new
// place. Compare dbus.MacRevertedText.
func DeviceFailedText(iface string, reason uint32) string {
	if iface == "" {
		iface = "the device"
	}
	if why := DeviceStateReasonLabel(reason); why != "" {
		return fmt.Sprintf("%s: connection failed - %s", iface, why)
	}
	// NetworkManager gave no reason. Still worth saying, because the State
	// column is the only other sign and it is easy to miss.
	return fmt.Sprintf("%s: connection failed", iface)
}

// SecretRequestPrompt is what the password popup says when NetworkManager
// asked for the key rather than the user reaching for it.
//
// The retry wording is the careful one. NetworkManager sets REQUEST_NEW after
// an association *timeout* as readily as after a rejection, so the key in the
// field is very often the right one -- the wireless link simply never finished
// handshaking. Telling the user their password is wrong would send them off to
// look up something that was never the problem, so it says what happened and
// leaves the judgement to them. See [DeviceReasonNoSecrets].
func SecretRequestPrompt(retrying bool) string {
	if retrying {
		return "NetworkManager refused the saved key.\nIt may still be right - an association\nthat times out looks the same."
	}
	return "NetworkManager is asking for this key."
}

// DeviceStateLabel is the word shown in the State column.
//
// "unavailable" and "failed" are kept distinct from "disconnected" on purpose:
// a radio that is switched off and a connection that just failed are both
// "not connected", but only one of them is something the user did.
func DeviceStateLabel(state int) string {
	switch state {
	case DeviceStateConnected:
		return "connected"
	case DeviceStateConnecting:
		return "connecting"
	case DeviceStateDisconnected:
		return "disconnected"
	case DeviceStateFailed:
		return "failed"
	case DeviceStateUnavailable:
		return "unavailable"
	case DeviceStateUnmanaged:
		return "unmanaged"
	}
	return "unknown"
}
