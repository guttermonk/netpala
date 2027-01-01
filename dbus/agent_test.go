package dbus

import (
	"strings"
	"testing"
	"time"

	"netpala/common"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/godbus/dbus/v5"
)

const (
	probePath = dbus.ObjectPath("/org/freedesktop/NetworkManager/Settings/7")
	wifiSec   = "802-11-wireless-security"
)

// wirelessConnection is what NetworkManager passes with a request: the
// connection with its secrets stripped. Measured against NetworkManager 1.56 --
// a request for 802-11-wireless-security arrives carrying key-mgmt and
// psk-flags and no psk at all.
func wirelessConnection(ssid string) map[string]map[string]dbus.Variant {
	return map[string]map[string]dbus.Variant{
		"connection":      {"id": dbus.MakeVariant(ssid)},
		"802-11-wireless": {"ssid": dbus.MakeVariant([]byte(ssid))},
		wifiSec: {
			"key-mgmt":  dbus.MakeVariant("wpa-psk"),
			"psk-flags": dbus.MakeVariant(uint32(0)),
		},
	}
}

// A request that cannot be answered has to be declined, not left hanging.
// NetworkManager is blocked on the call, and an agent that neither answers nor
// refuses turns a failed connection into a stalled one.
func TestARequestWithNoOneToAskIsDeclined(t *testing.T) {
	a := newSecretAgent(nil)
	// No prompt set at all: registered, but not yet wired to a running TUI.

	for name, flags := range map[string]uint32{
		// What a client-side Settings.Connection.GetSecrets produces. Observed
		// as 0x4 against NetworkManager 1.56.
		"user requested, no interaction": 0x4,
		"a new secret, no interaction":   secretsRequestNew,
		"nothing at all":                 0,
	} {
		t.Run(name, func(t *testing.T) {
			secrets, err := a.GetSecrets(
				wirelessConnection("home"), probePath, wifiSec, nil, flags)
			if err == nil {
				t.Fatalf("returned %v, want a refusal", secrets)
			}
			if !strings.HasSuffix(err.Name, ".Error.NoSecrets") {
				t.Errorf("error name %q; NetworkManager only reads NoSecrets as "+
					"\"this agent has nothing\"", err.Name)
			}
		})
	}
}

// Interactive requests reach the TUI, and what the user types comes back as the
// secret.
func TestAnInteractiveRequestIsAskedAndAnswered(t *testing.T) {
	a := newSecretAgent(nil)

	asked := make(chan common.SecretRequestMsg, 1)
	a.SetPrompt(func(msg tea.Msg) {
		if r, ok := msg.(common.SecretRequestMsg); ok {
			asked <- r
		}
	})

	type result struct {
		secrets map[string]map[string]dbus.Variant
		err     *dbus.Error
	}
	done := make(chan result, 1)
	go func() {
		s, e := a.GetSecrets(wirelessConnection("nikolatesla2"), probePath, wifiSec,
			[]string{"psk"}, secretsAllowInteraction|secretsRequestNew)
		done <- result{s, e}
	}()

	var req common.SecretRequestMsg
	select {
	case req = <-asked:
	case <-time.After(2 * time.Second):
		t.Fatal("the request never reached the prompt")
	}

	if req.SSID != "nikolatesla2" {
		t.Errorf("SSID = %q, want the one off the connection", req.SSID)
	}
	if !req.Retrying {
		t.Error("REQUEST_NEW did not arrive as a retry")
	}
	a.Answer(req.ID, "typed-by-the-user")

	select {
	case got := <-done:
		if got.err != nil {
			t.Fatalf("GetSecrets returned %v", got.err)
		}
		if v := got.secrets[wifiSec]["psk"].Value(); v != "typed-by-the-user" {
			t.Errorf("psk = %v, want what the user typed", v)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("GetSecrets never returned")
	}
}

// Escaping out of the prompt, or NetworkManager withdrawing the request, has to
// release the call. The empty string is a password someone could have typed, so
// cancelling cannot be signalled by the value alone.
func TestCancellingIsNotAnEmptyPassword(t *testing.T) {
	for name, cancel := range map[string]bool{"cancelled": true, "answered blank": false} {
		t.Run(name, func(t *testing.T) {
			a := newSecretAgent(nil)

			ids := make(chan string, 1)
			a.SetPrompt(func(msg tea.Msg) {
				if r, ok := msg.(common.SecretRequestMsg); ok {
					ids <- r.ID
				}
			})

			type result struct {
				secrets map[string]map[string]dbus.Variant
				err     *dbus.Error
			}
			done := make(chan result, 1)
			go func() {
				s, e := a.GetSecrets(wirelessConnection("home"), probePath, wifiSec,
					nil, secretsAllowInteraction|secretsRequestNew)
				done <- result{s, e}
			}()

			id := <-ids
			if cancel {
				a.Cancel(id)
			} else {
				a.Answer(id, "")
			}

			select {
			case got := <-done:
				if cancel {
					if got.err == nil {
						t.Error("a cancelled request returned secrets")
					}
					return
				}
				if got.err != nil {
					t.Fatalf("a blank answer was refused: %v", got.err)
				}
				if v := got.secrets[wifiSec]["psk"].Value(); v != "" {
					t.Errorf("psk = %v, want the empty string that was typed", v)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("GetSecrets never returned")
			}
		})
	}
}

// One prompt per connection and setting. NetworkManager can re-ask while the
// first is still up, and two popups for the same question would both be
// answered into the same channel.
func TestASecondRequestForTheSameSecretIsRefused(t *testing.T) {
	a := newSecretAgent(nil)

	ids := make(chan string, 2)
	a.SetPrompt(func(msg tea.Msg) {
		if r, ok := msg.(common.SecretRequestMsg); ok {
			ids <- r.ID
		}
	})

	go a.GetSecrets(wirelessConnection("home"), probePath, wifiSec,
		nil, secretsAllowInteraction|secretsRequestNew)
	id := <-ids

	_, err := a.GetSecrets(wirelessConnection("home"), probePath, wifiSec,
		nil, secretsAllowInteraction|secretsRequestNew)
	if err == nil {
		t.Error("a second request for the same secret was accepted")
	}

	a.Cancel(id)
}

// A secret NetworkManager did send along is handed straight back without
// bothering anyone. This is the case that should be invisible.
func TestASuppliedSecretIsReturnedWithoutAsking(t *testing.T) {
	a := newSecretAgent(nil)
	a.SetPrompt(func(tea.Msg) { t.Error("asked the user about a secret it was given") })

	settings := wirelessConnection("home")
	settings[wifiSec]["psk"] = dbus.MakeVariant("already-known")

	secrets, err := a.GetSecrets(settings, probePath, wifiSec, []string{"psk"}, 0)
	if err != nil {
		t.Fatalf("GetSecrets returned %v", err)
	}
	if v := secrets[wifiSec]["psk"].Value(); v != "already-known" {
		t.Errorf("psk = %v, want the one that came with the request", v)
	}
}

// REQUEST_NEW means NetworkManager will not take the stored key back. Handing
// it the same secret would be a loop: it fails, NetworkManager asks again,
// netpala answers the same thing.
func TestARetryIsNotAnsweredWithTheSuppliedSecret(t *testing.T) {
	a := newSecretAgent(nil)

	asked := make(chan common.SecretRequestMsg, 1)
	a.SetPrompt(func(msg tea.Msg) {
		if r, ok := msg.(common.SecretRequestMsg); ok {
			asked <- r
		}
	})

	settings := wirelessConnection("home")
	settings[wifiSec]["psk"] = dbus.MakeVariant("the-refused-one")

	go a.GetSecrets(settings, probePath, wifiSec, []string{"psk"},
		secretsAllowInteraction|secretsRequestNew)

	select {
	case req := <-asked:
		a.Cancel(req.ID)
	case <-time.After(2 * time.Second):
		t.Fatal("a retry was answered without asking, which loops")
	}
}

// netpala has one password field, so it can answer requests for one password.
// A request naming anything else is declined rather than half-answered:
// a partial reply leaves NetworkManager asking again for what is still missing.
func TestOnlyTheSecretsNetpalaCanSupplyAreAccepted(t *testing.T) {
	for name, tc := range map[string]struct {
		setting string
		hints   []string
		want    string
		ok      bool
	}{
		"psk by setting name":      {wifiSec, nil, "psk", true},
		"psk by hint":              {wifiSec, []string{"psk"}, "psk", true},
		"eap password by setting":  {"802-1x", nil, "password", true},
		"eap password by hint":     {"802-1x", []string{"password"}, "password", true},
		"a WEP key":                {wifiSec, []string{"wep-key0"}, "", false},
		"two secrets at once":      {"802-1x", []string{"identity", "password"}, "", false},
		"a VPN's secrets":          {"vpn", nil, "", false},
		"something netpala cannot": {"gsm", []string{"pin"}, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := secretKeyFor(tc.setting, tc.hints)
			if ok != tc.ok {
				t.Fatalf("accepted = %v, want %v", ok, tc.ok)
			}
			if got != tc.want {
				t.Errorf("key = %q, want %q", got, tc.want)
			}
		})
	}
}

// The prompt names the network, and the only place the name is available is the
// connection NetworkManager sends along -- the object path says nothing a user
// would recognise.
func TestTheRequestIsNamedAfterTheNetwork(t *testing.T) {
	if got := ssidOf(wirelessConnection("nikolatesla2")); got != "nikolatesla2" {
		t.Errorf("ssidOf = %q, want nikolatesla2", got)
	}

	// NetworkManager pads the SSID byte array it stores.
	padded := map[string]map[string]dbus.Variant{
		"802-11-wireless": {"ssid": dbus.MakeVariant([]byte("home\x00\x00"))},
	}
	if got := ssidOf(padded); got != "home" {
		t.Errorf("ssidOf = %q, want the trimmed SSID", got)
	}

	// A profile with no wireless section at all still has a name.
	named := map[string]map[string]dbus.Variant{
		"connection": {"id": dbus.MakeVariant("work-vpn")},
	}
	if got := ssidOf(named); got != "work-vpn" {
		t.Errorf("ssidOf = %q, want the connection id", got)
	}

	if got := ssidOf(map[string]map[string]dbus.Variant{}); got != "" {
		t.Errorf("ssidOf = %q, want the empty string", got)
	}
}
