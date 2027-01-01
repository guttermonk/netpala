package common

import (
	"strings"
	"testing"
)

// The whole point of this path is that the user is told why, so the wording is
// the thing under test rather than an implementation detail behind it.
func TestTheReasonsWorthNamingAreNamed(t *testing.T) {
	for reason, want := range map[uint32]string{
		DeviceReasonSupplicantTimeout: "supplicant timed out associating",
		DeviceReasonSSIDNotFound:      "SSID not found",
		DeviceReasonDHCPFailed:        "DHCP failed",
		DeviceReasonCarrier:           "carrier lost",
	} {
		if got := DeviceStateReasonLabel(reason); got != want {
			t.Errorf("reason %d = %q, want %q", reason, got, want)
		}
	}
}

// NO_SECRETS is the one that misleads. A profile holding a perfectly good
// stored key reports it too: after an association timeout NetworkManager asks
// for a *new* secret, which bypasses the stored one and needs a registered
// agent to answer. Calling that a wrong password sends the user off to retype a
// key that was never the problem.
func TestNoSecretsDoesNotClaimThePasswordIsWrong(t *testing.T) {
	got := DeviceStateReasonLabel(DeviceReasonNoSecrets)

	if got == "" {
		t.Fatal("no secrets has no label at all")
	}
	for _, forbidden := range []string{"wrong", "incorrect", "invalid"} {
		if strings.Contains(strings.ToLower(got), forbidden) {
			t.Errorf("label %q says the password is %s; it is not known to be", got, forbidden)
		}
	}
	if !strings.Contains(got, "no secrets") {
		t.Errorf("label %q does not name the reason NetworkManager reported", got)
	}
}

// An absent reason is not an unrecognised one. NONE and UNKNOWN mean
// NetworkManager had nothing to say, and "reason 0" is worse than silence.
func TestNoReasonGivenReadsAsNothingRatherThanAsANumber(t *testing.T) {
	for _, reason := range []uint32{DeviceReasonNone, DeviceReasonUnknown} {
		if got := DeviceStateReasonLabel(reason); got != "" {
			t.Errorf("reason %d = %q, want the empty string", reason, got)
		}
	}
}

// NetworkManager defines close to eighty of these and keeps adding them. One
// netpala has never heard of still has to come out as something lookup-able
// rather than as an empty alert.
func TestAnUnrecognisedReasonFallsBackToItsNumber(t *testing.T) {
	if got, want := DeviceStateReasonLabel(4242), "reason 4242"; got != want {
		t.Errorf("DeviceStateReasonLabel(4242) = %q, want %q", got, want)
	}
}

func TestTheFailureMessageNamesTheDeviceAndTheReason(t *testing.T) {
	got := DeviceFailedText("wlp192s0", DeviceReasonSupplicantTimeout)

	if !strings.Contains(got, "wlp192s0") {
		t.Errorf("%q does not name the device", got)
	}
	if !strings.Contains(got, "supplicant timed out associating") {
		t.Errorf("%q does not give the reason", got)
	}
}

// A failure with no reason is still worth announcing: the State column is the
// only other sign and it is easy to miss. It must not trail off into a dangling
// separator when there is nothing to put after one.
func TestTheFailureMessageStandsAloneWithoutAReason(t *testing.T) {
	got := DeviceFailedText("wlp192s0", DeviceReasonNone)

	if want := "wlp192s0: connection failed"; got != want {
		t.Errorf("DeviceFailedText = %q, want exactly %q", got, want)
	}
}
