package dbus

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"netpala/common"
	"netpala/network"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/godbus/dbus/v5"
)

// Where NetworkManager expects to find a secret agent, and how it is told one
// exists. The object path is not a choice: NetworkManager calls the agent back
// on the well-known path, so exporting anywhere else registers an agent it can
// never reach.
const (
	agentPath      = "/org/freedesktop/NetworkManager/SecretAgent"
	agentIF        = "org.freedesktop.NetworkManager.SecretAgent"
	agentManager   = "/org/freedesktop/NetworkManager/AgentManager"
	agentManagerIF = "org.freedesktop.NetworkManager.AgentManager"
	// agentID identifies this agent to NetworkManager. Reverse-DNS by
	// convention; it appears in NetworkManager's logs when an agent answers.
	agentID = "org.netpala"
)

// NM_SECRET_AGENT_GET_SECRETS_FLAGS, the part of the request that says what
// kind of answer is acceptable.
const (
	// secretsAllowInteraction permits asking the user. Without it an agent that
	// does not already know the answer has to decline.
	secretsAllowInteraction = uint32(0x1)
	// secretsRequestNew means NetworkManager wants a *new* secret and will not
	// accept the stored one. It sets this after an association fails, having
	// concluded the saved key is wrong -- which, for a connection that timed out
	// associating rather than being rejected, it is not. See GetSecrets.
	secretsRequestNew = uint32(0x2)
)

// agentAnswerTimeout is how long a prompt may go unanswered before the request
// is declined.
//
// NetworkManager has its own timeout on an agent and will give up on a
// connection that never comes back. Declining first keeps the accounting
// straight: the pending entry is released, the goroutine ends, and the next
// request for the same connection is not blocked behind an abandoned one.
const agentAnswerTimeout = 100 * time.Second

// SecretAgent answers NetworkManager's requests for connection secrets.
//
// Without one registered, a failed association is the end of the road. When
// NetworkManager decides it needs a password it does not have, it asks the
// agents; with none listening the activation fails outright with "No agents
// were available for this request" and the profile is left blocked for
// autoconnect. Toggling the radio does not clear that, which is why a
// connection in this state could not be recovered from inside netpala at all --
// the only way back was another program that does register an agent, nmtui or
// nm-applet, whose presence fixed it as a side effect of existing.
//
// netpala reads secrets for the editors through Settings.Connection.GetSecrets,
// which is a different thing: that is netpala asking NetworkManager. This is
// NetworkManager asking netpala.
type SecretAgent struct {
	conn *dbus.Conn

	// prompt delivers a request to the TUI. Set once, after the program exists,
	// and read from the D-Bus goroutines that serve GetSecrets.
	promptMu sync.RWMutex
	prompt   func(tea.Msg)

	// pending maps a request to the channel its handler is blocked on. Keyed the
	// same way CancelGetSecrets identifies a request, so a cancel can find the
	// call it belongs to.
	mu       sync.Mutex
	pending  map[string]chan string
	answered map[string]bool

	registered bool
}

// NewSecretAgent exports the agent and registers it with NetworkManager.
//
// A failure is returned rather than fatal. netpala worked without an agent
// before this existed and still does; losing it costs the recovery path, not
// the program.
func NewSecretAgent(conn *dbus.Conn) (*SecretAgent, error) {
	if conn == nil {
		return nil, fmt.Errorf("no bus connection")
	}

	a := newSecretAgent(conn)

	// No introspection data alongside it. NetworkManager calls the methods
	// directly and never asks, and the one tool that would consume it -- busctl
	// as the user -- is refused by the system bus policy before it reaches us,
	// so the only thing it would buy is a vendored subpackage and a vendorHash.
	if err := conn.Export(a, agentPath, agentIF); err != nil {
		return nil, fmt.Errorf("failed to export secret agent: %w", err)
	}

	call := conn.Object(network.NMDest, agentManager).Call(agentManagerIF+".Register", 0, agentID)
	if call.Err != nil {
		return nil, fmt.Errorf("failed to register secret agent: %w", call.Err)
	}
	a.registered = true

	return a, nil
}

// newSecretAgent builds one without touching the bus.
//
// Split out because everything the agent decides -- which requests it can
// answer, what the flags mean, how a prompt is matched to its answer -- is
// reachable without a connection now that it no longer reads secrets back from
// NetworkManager, and that is the part worth testing.
func newSecretAgent(conn *dbus.Conn) *SecretAgent {
	return &SecretAgent{
		conn:     conn,
		pending:  map[string]chan string{},
		answered: map[string]bool{},
	}
}

// SetPrompt hands the agent the way to reach the TUI.
//
// Separate from construction because of an ordering problem with no other way
// out: the agent belongs to the model, the model is built before the program
// that runs it, and the only way to push a message in from a D-Bus goroutine is
// the program's Send. So the agent is registered first and learns how to ask
// second. A request arriving in between is declined rather than dropped
// silently -- see GetSecrets.
func (a *SecretAgent) SetPrompt(prompt func(tea.Msg)) {
	if a == nil {
		return
	}
	a.promptMu.Lock()
	defer a.promptMu.Unlock()
	a.prompt = prompt
}

// Unregister takes the agent back off the bus. Called on the way out, so that
// NetworkManager stops asking a program that is no longer there.
func (a *SecretAgent) Unregister() {
	if a == nil || !a.registered {
		return
	}
	a.registered = false
	a.conn.Object(network.NMDest, agentManager).Call(agentManagerIF+".Unregister", 0)
}

// GetSecrets answers NetworkManager's request for one setting's secrets.
//
// Runs on its own goroutine -- godbus dispatches each incoming call with `go
// conn.handleCall` -- so blocking here while the user is asked does not stall
// the bus connection or anything else netpala is doing.
//
// The flags decide almost everything:
//
// Without REQUEST_NEW, NetworkManager will take the secret it sent along, if it
// sent one. That is handed straight back with no prompt, which is the case that
// should be invisible.
//
// With REQUEST_NEW it has decided the stored secret is wrong and will not take
// it back. This is the case that matters and the one that has to be got right:
// NetworkManager sets it after an association *timeout* as readily as after a
// rejection, so a profile holding a perfectly good key lands here. Handing the
// same key back would be a loop -- it fails, NetworkManager asks again, netpala
// answers the same thing -- so a person is asked instead, which is what breaks
// it. The prompt cannot offer the saved key to accept unchanged; see the note
// on re-entrancy below for why not.
//
// Either way, a request that cannot be answered is *declined*, never left. The
// call is one NetworkManager is blocked on, and an agent that neither answers
// nor refuses turns a failed connection into a stalled one.
func (a *SecretAgent) GetSecrets(
	settings map[string]map[string]dbus.Variant,
	connectionPath dbus.ObjectPath,
	settingName string,
	hints []string,
	flags uint32,
) (map[string]map[string]dbus.Variant, *dbus.Error) {
	key, ok := secretKeyFor(settingName, hints)
	if !ok {
		// A VPN's secrets, a WEP key, a modem PIN. netpala has no form for any
		// of them, and a password popup that wrote its answer into the wrong
		// field would be worse than declining.
		return nil, agentError("netpala does not handle " + settingName)
	}

	// Whatever NetworkManager chose to send along, and nothing else.
	//
	// Reading the key off the profile here to answer with, or to pre-fill the
	// prompt, is the obvious thing to reach for and it deadlocks:
	// Settings.Connection.GetSecrets is a call into NetworkManager, made from
	// inside a call NetworkManager is waiting on, for the same secret. Both
	// sides then wait for the other, measured and confirmed. An agent answers
	// out of what it was handed and out of its own store; asking the service
	// that is asking it is never right.
	//
	// In practice that leaves nothing: NetworkManager strips the secrets an
	// agent is not entitled to before passing the connection on. A request
	// carrying 802-11-wireless-security arrives with key-mgmt and psk-flags and
	// no psk. So the prompt asks rather than offering a retry, and the one
	// thing it must not do is imply the saved key was wrong.
	stored := secretFrom(settings, settingName, key)

	if flags&secretsRequestNew == 0 && stored != "" {
		// NetworkManager sent the secret along and wants it back. Rare, and the
		// case that should be invisible when it happens.
		return secretReply(settingName, key, stored), nil
	}
	if flags&secretsAllowInteraction == 0 {
		// Nothing to give and no one to ask. Declining is the only answer, and
		// it is an answer: NetworkManager moves on to the next agent and fails
		// the activation cleanly rather than waiting out a timeout.
		return nil, agentError("no secret for " + settingName + " and netpala cannot ask")
	}

	answer, err := a.ask(connectionPath, settingName, ssidOf(settings), flags&secretsRequestNew != 0)
	if err != nil {
		return nil, err
	}
	return secretReply(settingName, key, answer), nil
}

// CancelGetSecrets withdraws a request netpala is still sitting on.
//
// NetworkManager sends this when the activation it was asking for has gone
// away. Without it the prompt would stay on screen waiting to answer a question
// nobody is listening to any more.
func (a *SecretAgent) CancelGetSecrets(
	connectionPath dbus.ObjectPath,
	settingName string,
) *dbus.Error {
	a.cancel(requestKey(connectionPath, settingName))
	return nil
}

// SaveSecrets and DeleteSecrets are NetworkManager handing an agent the
// secrets it owns to store. netpala declares none as agent-owned -- every
// profile it writes keeps its key in the profile, where NetworkManager holds it
// -- so there is nothing to do and nothing to delete.
//
// They are still exported. An agent missing a method of the interface answers
// UnknownMethod rather than nothing, which NetworkManager logs as a broken
// agent.
func (a *SecretAgent) SaveSecrets(
	settings map[string]map[string]dbus.Variant,
	connectionPath dbus.ObjectPath,
) *dbus.Error {
	return nil
}

func (a *SecretAgent) DeleteSecrets(
	settings map[string]map[string]dbus.Variant,
	connectionPath dbus.ObjectPath,
) *dbus.Error {
	return nil
}

// ask puts the request in front of the user and waits for the answer.
func (a *SecretAgent) ask(
	connectionPath dbus.ObjectPath,
	settingName, ssid string,
	retry bool,
) (string, *dbus.Error) {
	a.promptMu.RLock()
	prompt := a.prompt
	a.promptMu.RUnlock()
	if prompt == nil {
		// Registered but not yet wired to the TUI, or on the way out. Declining
		// is the honest answer; a request queued against a program that cannot
		// draw would simply time out.
		return "", agentError("netpala cannot ask for a secret right now")
	}

	id := requestKey(connectionPath, settingName)

	a.mu.Lock()
	if _, busy := a.pending[id]; busy {
		a.mu.Unlock()
		// One prompt per connection and setting. NetworkManager can re-ask
		// while the first is still up, and two popups for the same question
		// would both be answered into the same channel.
		return "", agentError("already asking for this secret")
	}
	// Buffered, so answering never blocks on a handler that has already given
	// up and stopped reading.
	reply := make(chan string, 1)
	a.pending[id] = reply
	delete(a.answered, id)
	a.mu.Unlock()

	defer func() {
		a.mu.Lock()
		delete(a.pending, id)
		delete(a.answered, id)
		a.mu.Unlock()
	}()

	prompt(common.SecretRequestMsg{
		ID:       id,
		SSID:     ssid,
		Setting:  settingName,
		Retrying: retry,
	})

	select {
	case secret := <-reply:
		a.mu.Lock()
		answered := a.answered[id]
		a.mu.Unlock()
		if !answered {
			// Cancelled, by the user pressing escape or by NetworkManager
			// withdrawing the request.
			return "", agentError("cancelled")
		}
		return secret, nil
	case <-time.After(agentAnswerTimeout):
		prompt(common.SecretRequestTimedOutMsg{ID: id})
		return "", agentError("timed out waiting for a secret")
	}
}

// Answer delivers what the user typed. Called from the TUI.
//
// A request that is no longer pending -- timed out, or withdrawn while the
// popup was up -- is dropped rather than being an error: the popup closing is
// the same keypress either way, and there is nothing for the user to do about
// it.
func (a *SecretAgent) Answer(id, secret string) {
	a.deliver(id, secret, true)
}

// Cancel declines a request, from the TUI side.
func (a *SecretAgent) Cancel(id string) {
	a.deliver(id, "", false)
}

func (a *SecretAgent) cancel(id string) { a.deliver(id, "", false) }

func (a *SecretAgent) deliver(id, secret string, answered bool) {
	if a == nil {
		return
	}
	a.mu.Lock()
	reply, waiting := a.pending[id]
	if waiting {
		a.answered[id] = answered
	}
	a.mu.Unlock()
	if !waiting {
		return
	}
	select {
	case reply <- secret:
	default:
	}
}

// secretFrom is the secret out of the connection NetworkManager sent with the
// request, if it sent one.
//
// Usually it does not: NetworkManager strips the secrets an agent is not
// entitled to before passing the connection on, which for the request that
// matters here -- "I need a new password" -- is all of them. An empty answer is
// therefore the normal case and not an error; the prompt opens on an empty
// field and asks.
func secretFrom(
	settings map[string]map[string]dbus.Variant, settingName, key string,
) string {
	v, ok := settings[settingName][key]
	if !ok {
		return ""
	}
	s, _ := v.Value().(string)
	return s
}

// requestKey identifies a request the way CancelGetSecrets does, by the
// connection and the setting it is for.
func requestKey(connectionPath dbus.ObjectPath, settingName string) string {
	return string(connectionPath) + "/" + settingName
}

// secretKeyFor is the field a request is after, and whether netpala can supply
// it at all.
//
// The hints are NetworkManager naming the exact keys it wants, which is the
// authoritative answer when it gives them. It does not always, so the setting
// name carries the default: a pre-shared key for WPA-PSK and SAE, the password
// for EAP. Both are a single string the password popup can ask for.
//
// Everything else is declined. A WEP key is refused for the same reason netpala
// will not write one, and a request naming several secrets at once cannot be
// answered by a popup with one field.
func secretKeyFor(settingName string, hints []string) (string, bool) {
	known := map[string]bool{"psk": true, "password": true}

	var named string
	for _, h := range hints {
		if !known[h] {
			// A hint netpala cannot answer makes the whole request one it
			// cannot answer: a partial reply leaves NetworkManager asking again
			// for what is still missing.
			return "", false
		}
		if named != "" && named != h {
			return "", false
		}
		named = h
	}
	if named != "" {
		return named, true
	}

	switch settingName {
	case "802-11-wireless-security":
		return "psk", true
	case "802-1x":
		return "password", true
	}
	return "", false
}

// secretReply is the shape NetworkManager wants an answer in: the setting it
// asked about, carrying the key it asked for.
func secretReply(settingName, key, secret string) map[string]map[string]dbus.Variant {
	return map[string]map[string]dbus.Variant{
		settingName: {key: dbus.MakeVariant(secret)},
	}
}

// ssidOf names the network a request is about, so the prompt can say what it is
// asking for.
//
// NetworkManager passes the whole connection with the request, secrets
// stripped, which is the only place the name is available -- the object path
// says nothing a user would recognise.
func ssidOf(settings map[string]map[string]dbus.Variant) string {
	if wireless, ok := settings["802-11-wireless"]; ok {
		if v, ok := wireless["ssid"]; ok {
			if b, ok := v.Value().([]byte); ok {
				// An SSID is bytes, and NetworkManager pads the array it
				// stores. Same trim as every other reader of this field.
				return strings.TrimRight(string(b), "\x00")
			}
		}
	}
	if conn, ok := settings["connection"]; ok {
		if v, ok := conn["id"]; ok {
			if s, ok := v.Value().(string); ok {
				return s
			}
		}
	}
	return ""
}

// agentError is the refusal NetworkManager understands.
//
// The name matters more than the message: NetworkManager reads
// SecretAgent.Error.NoSecrets as "this agent has nothing for you", moves on to
// the next agent, and fails the activation cleanly once they all say so. An
// arbitrary error name is logged as a malfunctioning agent instead.
func agentError(reason string) *dbus.Error {
	return &dbus.Error{
		Name: agentIF + ".Error.NoSecrets",
		Body: []any{reason},
	}
}
