package common

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

// An SSID is whatever the access point says it is, so it arrives as arbitrary
// bytes and gets rendered as a label. A control character in one is never
// anything but an attempt on the terminal.
func TestSanitizeSSIDStripsControlCharacters(t *testing.T) {
	tests := []struct {
		name string
		ssid string
		want string
	}{
		{"ESC", "home\x1bnet", "home[?]net"},
		{"a whole CSI sequence", "\x1b[31mhome", "[?][31mhome"},
		{"8-bit C1 CSI", "home\u009b31mnet", "home[?]31mnet"},
		{"NUL", "home\x00net", "home[?]net"},
		{"DEL", "home\x7fnet", "home[?]net"},
		{"newline and tab", "home\n\tnet", "home[?]net"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := SanitizeSSID(tt.ssid, "[?]")
			if got != tt.want {
				t.Errorf("SanitizeSSID(%q) = %q, want %q", tt.ssid, got, tt.want)
			}
			if strings.ContainsFunc(got, func(r rune) bool { return r < 0x20 || (r >= 0x7f && r <= 0x9f) }) {
				t.Errorf("SanitizeSSID(%q) = %q, which still carries a control character", tt.ssid, got)
			}
		})
	}
}

// The reason the control characters have to go, stated as the thing that used
// to happen. lipgloss Style.Render hands the string to cellbuf.Wrap whenever a
// Width is set, and Wrap decodes it with a parser whose parameter buffer holds
// 32; on x/ansi 0.11.9 a longer sequence indexed off the end of it rather than
// dropping what it could not store. wpa-eap.go renders SSIDSelected at
// Width(36) and mac_select.go renders the name at Width(54), so an access
// point could name itself into crashing the pane that asks for its password.
// Sanitizing first means no sequence survives to be parsed at all.
func TestSanitizeSSIDDefusesAnOverlongEscapeSequence(t *testing.T) {
	hostile := "\x1b[" + strings.Repeat("1;", 33) + "1m" + "evil-ap"

	safe := SanitizeSSID(hostile, "[?]")
	if strings.ContainsRune(safe, 0x1b) {
		t.Fatalf("SanitizeSSID left an ESC in %q", safe)
	}

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("rendering the sanitized name panicked: %v", r)
		}
	}()
	lipgloss.NewStyle().Bold(true).Width(36).Align(lipgloss.Center).Render(safe)
}

// The emoji stripping this function was written for, unchanged by the control
// characters joining it.
func TestSanitizeSSIDStillStripsEmoji(t *testing.T) {
	tests := []struct {
		name string
		ssid string
		want string
	}{
		{"pictograph", "home\U0001F600net", "home[?]net"},
		{"a run collapses to one replacement", "home\U0001F600\U0001F601net", "home[?]net"},
		{"misc symbol", "home☀net", "home[?]net"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SanitizeSSID(tt.ssid, "[?]"); got != tt.want {
				t.Errorf("SanitizeSSID(%q) = %q, want %q", tt.ssid, got, tt.want)
			}
		})
	}
}

// The other half of the job: a name that is merely not ASCII is a name, and
// comes through as it was broadcast.
func TestSanitizeSSIDLeavesOrdinaryNamesAlone(t *testing.T) {
	for _, ssid := range []string{
		"HOME-5G",
		"Café du Coin",
		"eduroam",
		"ホームネットワーク",
		"Привет",
		"guest wifi (2.4 GHz)",
		"100% free!",
	} {
		if got := SanitizeSSID(ssid, "[?]"); got != ssid {
			t.Errorf("SanitizeSSID(%q) = %q, want it untouched", ssid, got)
		}
	}
}
