package main

import (
	"fmt"
	"netpala/common"
	"netpala/config"
	"netpala/dbus"
	"netpala/models"
	"netpala/network"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	godbus "github.com/godbus/dbus/v5"
	overlay "github.com/rmhubbert/bubbletea-overlay"
	"go.dalton.dog/bubbleup"
)

// What an accepted confirmation popup carries out.
const (
	confirmDeleteNetwork = iota
	confirmStartService
	confirmDeleteVpn
	confirmApplyResolver
)

type NetpalaData struct {
	Width, Height int
	selectedBox   int
	SelectedEntry int

	DeviceData []common.Device
	// VpnData is what the pane shows: NetworkManager profiles followed by
	// vendor daemons. Kept as one slice so navigation, selection and the
	// layout all work on a single list.
	//
	// The two halves are held separately because they refresh independently --
	// profiles on NetworkManager's signals, providers on the timer -- and an
	// update to one must not discard the other.
	VpnData         []common.VpnConnection
	VpnProfiles     []common.VpnConnection
	VpnProviders    []common.VpnConnection
	SecurityData    []common.SecurityService
	KnownNetworks   []common.KnownNetwork
	ScannedNetworks []common.ScannedNetwork

	// What the machine actually resolves through, and what NetworkManager
	// configured. They differ when something outside NM owns resolv.conf.
	EffectiveDNS []string
	AppliedDNS   []string

	Tables    models.TablesModel
	StatusBar models.StatusBarData

	Overlay      overlay.Model
	Form         models.WpaEapForm
	Confirmation models.Confirmation
	// Agent answers NetworkManager's requests for secrets. A pointer, and
	// shared with the copy the runtime holds: it is registered before the
	// program exists and learns how to reach the TUI afterwards.
	//
	// Nil when registration failed, which netpala survives -- it did not have
	// one at all until recently. Every method on it tolerates a nil receiver so
	// that the call sites do not each have to check.
	Agent *dbus.SecretAgent

	PasswordForm models.PasswordInput
	DnsForm      models.DnsSelect
	MacForm      models.MacSelect
	VpnForm      models.VpnImport
	HelpForm     models.HelpPopup

	SelectedNetwork common.ScannedNetwork
	DnsTarget       common.DNSTarget
	MacTarget       common.KnownNetwork
	// VpnTarget is the profile a confirmed deletion will remove. Held by value
	// rather than by row index for the same reason pendingStartUnit is: a
	// refresh can rewrite VpnData while the prompt is up, and a stale index
	// would delete whatever had moved into that row.
	VpnTarget common.VpnConnection
	// NetworkTarget is the same thing for a wireless profile. It used to be
	// carried in SelectedNetwork, which meant packing a KnownNetwork into a
	// ScannedNetwork and reading a connection path out of a field that
	// describes an access point.
	NetworkTarget common.KnownNetwork
	// EditTarget is the profile whose credentials are being changed. Held for
	// the same reason as the others, and for one more: the EAP form opens on
	// what the profile holds, which has to be read off the bus first, so the
	// row can have moved by the time the form is ready to show.
	EditTarget common.KnownNetwork
	// NMMacDefault is what NetworkManager's global wifi.cloned-mac-address
	// resolves to, read once so the MAC picker can name what "Default" means.
	NMMacDefault string

	// Unit waiting to be stopped once the live connection has been moved off
	// it. Set when the DNS picker is opened to choose a replacement resolver,
	// cleared if that choice is cancelled.
	pendingStopUnit string

	// What the confirmation popup will do if accepted. One popup serves both
	// deleting a network and starting a service that asks for consent, so the
	// intent has to be recorded when it opens rather than inferred later.
	confirmAction int
	// Unit awaiting consent before being started, for confirmStartService.
	pendingStartUnit string

	// Which profile was live at the last refresh, so connecting to a network
	// can be told apart from merely refreshing while already on it.
	lastConnectedPath godbus.ObjectPath
	connectionTracked bool
	PopupState        int // -1: none, 0: eap, 1: confirm, 2: password, 3: dns, 4: mac, 5: vpn import, 6: help

	Alert               bubbleup.AlertModel
	InitialLoadComplete bool
	Conn                *godbus.Conn
	Err                 error
	DBusSignals         chan *godbus.Signal

	// Configuration
	Config *config.Config
	KeyMap config.AppKeyMap
	Colors config.Colors
}

// The initial command to load all data at startup.
func loadInitialData(Conn *godbus.Conn, securityServices []common.SecurityServiceConfig, vpnProviders []common.VpnProviderConfig) tea.Cmd {
	return func() tea.Msg {
		// Step 1: Fetch all data first to ensure we have both lists.
		devices := network.GetDevicesData(Conn)
		vpns := network.GetVpnData(Conn)
		providers := network.GetVpnProviders(Conn, vpnProviders)
		security := network.GetSecurityServices(Conn, securityServices)
		known := network.GetKnownNetworks(Conn)
		scanned := network.GetScannedNetworks(Conn)

		// Step 2: Perform the filtering logic on the initial data.
		knownSSIDs := make(map[string]struct{})
		for _, k := range known {
			knownSSIDs[k.SSID] = struct{}{}
		}

		var filteredScanned []common.ScannedNetwork
		for _, s := range scanned {
			if _, exists := knownSSIDs[s.SSID]; !exists {
				filteredScanned = append(filteredScanned, s)
			}
		}
		common.SortDevicesBySignal(filteredScanned)

		// Step 3: Send the final, filtered data to the UI in a single batch.
		return tea.BatchMsg{
			func() tea.Msg { return common.DeviceUpdateMsg(devices) },
			func() tea.Msg { return common.KnownNetworksUpdateMsg(known) },
			func() tea.Msg { return common.ScannedNetworksUpdateMsg(filteredScanned) },
			func() tea.Msg { return common.VpnUpdateMsg(vpns) },
			func() tea.Msg { return common.VpnProvidersUpdateMsg(providers) },
			func() tea.Msg { return common.SecurityUpdateMsg(security) },
			func() tea.Msg {
				return common.DnsStateMsg{
					Effective: common.SystemResolvers(),
					Applied:   network.AppliedResolvers(Conn),
				}
			},
		}
	}
}

// visiblePanes lists the panes currently on screen, in display order. VPN and
// Security disappear when empty, so navigation has to be driven by this rather
// than by a fixed count.
func (m NetpalaData) visiblePanes() []int {
	// VPN sits directly under Known Networks, so the two profile lists -- the
	// things you connect to -- are together, and its columns read against the
	// grid above them. New Networks is discovery and comes after.
	panes := []int{common.PaneKnown}
	if len(m.VpnData) > 0 {
		panes = append(panes, common.PaneVPN)
	}
	panes = append(panes, common.PaneScanned)
	if len(m.SecurityData) > 0 {
		panes = append(panes, common.PaneSecurity)
	}
	return append(panes, common.PaneDevice)
}

// paneEntryCount is how many selectable rows a pane holds.
func (m NetpalaData) paneEntryCount(pane int) int {
	switch pane {
	case common.PaneKnown:
		return len(m.KnownNetworks)
	case common.PaneScanned:
		return len(m.ScannedNetworks)
	case common.PaneVPN:
		return len(m.VpnData)
	case common.PaneSecurity:
		return len(m.SecurityData)
	case common.PaneDevice:
		return len(m.DeviceData)
	}
	return 0
}

// stepPane moves the selection by delta panes, skipping hidden ones. If the
// current pane just disappeared, it falls back to the first visible one.
func (m *NetpalaData) stepPane(delta int) {
	panes := m.visiblePanes()

	current := 0
	for i, p := range panes {
		if p == m.selectedBox {
			current = i
			break
		}
	}

	m.selectedBox = panes[(current+delta+len(panes))%len(panes)]
	m.SelectedEntry = 0
}

// dnsService returns the configured unit that answers DNS on loopback, if one
// is installed. It is the other half of the DNSCrypt option in the DNS picker:
// the profile setting says where to send queries, this unit is what answers
// them, and netpala keeps the two in step for the live connection.
func (m NetpalaData) dnsService() (common.SecurityService, bool) {
	for _, s := range m.SecurityData {
		if s.ProvidesDNS {
			return s, true
		}
	}
	return common.SecurityService{}, false
}

// connectedNetwork returns the profile currently in use.
func (m NetpalaData) connectedNetwork() (common.KnownNetwork, bool) {
	for _, n := range m.KnownNetworks {
		if n.Connected {
			return n, true
		}
	}
	return common.KnownNetwork{}, false
}

// startDNSServiceCmd starts the local resolver if it is installed and not
// already running. Returns nil when there is nothing to do, so callers can
// hand the result straight to tea.Sequence.
func (m NetpalaData) startDNSServiceCmd() tea.Cmd {
	svc, ok := m.dnsService()
	if !ok || svc.Active {
		return nil
	}
	return dbus.ToggleSecurityServiceCmd(m.Conn, svc, m.Config.Security.Services)
}

// openStartConfirmation puts the service's consent text on screen and records
// which unit is waiting on the answer.
//
// The unit is remembered by name rather than by index: refreshes rewrite
// SecurityData while the popup is open, and a stale index would start whatever
// happened to land in that row.
func (m *NetpalaData) openStartConfirmation(svc common.SecurityService) {
	m.PopupState = 1
	m.confirmAction = confirmStartService
	m.pendingStartUnit = svc.Unit
	m.Confirmation = models.ModelConfirmation(m.Colors, m.Config.KeyBindings)
	m.Confirmation.Message = svc.Confirm
	m.Overlay = updateOverlayModel(*m, &m.Confirmation)
}

// refreshVpnProvidersCmd re-reads the vendor daemons. Needs the configuration,
// which is why it lives here rather than in the dbus package with the rest.
func (m NetpalaData) refreshVpnProvidersCmd() tea.Cmd {
	providers := m.Config.VPN.Providers
	conn := m.Conn
	return func() tea.Msg {
		return common.VpnProvidersUpdateMsg(network.GetVpnProviders(conn, providers))
	}
}

// rebuildVpnData joins the two sources into the list the pane shows.
//
// Profiles first, so the rows netpala can actually manage are the ones under
// the cursor by default, and so the order does not shuffle when a daemon
// appears or goes away.
func (m *NetpalaData) rebuildVpnData() {
	combined := make([]common.VpnConnection, 0, len(m.VpnProfiles)+len(m.VpnProviders))
	combined = append(combined, m.VpnProfiles...)
	combined = append(combined, m.VpnProviders...)
	m.VpnData = combined
	m.clampSelection()
}

// selectedVpn is the row under the cursor, if the VPN pane holds one.
func (m NetpalaData) selectedVpn() (common.VpnConnection, bool) {
	if m.selectedBox != common.PaneVPN || m.SelectedEntry >= len(m.VpnData) {
		return common.VpnConnection{}, false
	}
	return m.VpnData[m.SelectedEntry], true
}

// notForDaemonsCmd explains why a key did nothing on a vendor-daemon row.
//
// Silence would be worse: the key works on the row above, so nothing happening
// reads as a bug rather than as "there is no profile here to change".
func (m NetpalaData) notForDaemonsCmd(action string, v common.VpnConnection) tea.Cmd {
	return m.Alert.NewAlertCmd(bubbleup.InfoKey, fmt.Sprintf(
		"%s is run by %s, not by NetworkManager - there is no profile to %s",
		v.Name, v.Unit, action))
}

// vpnNameTaken reports whether a VPN profile of this name already exists.
func (m NetpalaData) vpnNameTaken(id string) bool {
	for _, v := range m.VpnData {
		if v.Name == id {
			return true
		}
	}
	return false
}

// openDeleteVpnConfirmation asks before removing a saved VPN profile.
//
// Always asks, unlike the Security pane's start-only gate: deleting is not a
// toggle, and there is nothing to switch back on afterwards. A WireGuard
// profile in particular takes its private key with it, and netpala has no way
// to put that back.
func (m *NetpalaData) openDeleteVpnConfirmation(vpn common.VpnConnection) {
	m.PopupState = 1
	m.confirmAction = confirmDeleteVpn
	m.VpnTarget = vpn
	m.Confirmation = models.ModelConfirmation(m.Colors, m.Config.KeyBindings)

	msg := fmt.Sprintf("Are you sure you want to delete the VPN connection '%s'?\n", vpn.Name)
	if vpn.ConnType == "WireGuard" {
		msg += "\nIts private key is stored in the profile and will go with it.\n"
	}
	m.Confirmation.Message = msg

	m.Overlay = updateOverlayModel(*m, &m.Confirmation)
}

// toggleSecurityCmd starts or stops a unit, and nothing else.
func (m NetpalaData) toggleSecurityCmd(svc common.SecurityService) tea.Cmd {
	return dbus.ToggleSecurityServiceCmd(m.Conn, svc, m.Config.Security.Services)
}

// toggleSecurityWithResolverCmd starts the local resolver and points the live
// connection at it.
//
// Sequenced rather than batched: the resolver has to be listening before
// resolv.conf starts naming it, or there is a window where every lookup on the
// machine goes to a port with nothing behind it.
func (m NetpalaData) toggleSecurityWithResolverCmd(svc common.SecurityService) tea.Cmd {
	toggle := m.toggleSecurityCmd(svc)
	setDns := m.setConnectedDNSCmd()
	if setDns == nil {
		return toggle
	}
	return tea.Sequence(toggle, setDns)
}

// shouldAskApplyResolver reports whether starting this unit raises a question
// worth putting to the user: it answers DNS, and the live connection is not
// pointed at it yet.
func (m NetpalaData) shouldAskApplyResolver(svc common.SecurityService) bool {
	if !svc.ProvidesDNS || svc.Active {
		return false
	}
	// setConnectedDNSCmd is nil when there is nothing connected, or when the
	// connection already resolves through it -- in both cases there is nothing
	// to decide.
	return m.setConnectedDNSCmd() != nil
}

// openApplyResolverConfirmation asks whether the live connection should start
// resolving through the local resolver being switched on.
//
// Netpala used to do this without asking, on the reasoning that a resolver
// answering nobody is pointless. But it rewrites the network profile and moves
// every lookup on the machine, which is a larger thing than "start a service"
// and not what the keypress said it would do. Asking also leaves room for the
// legitimate answer of running the resolver for something else to use.
//
// Declining still starts the unit. The question is only about DNS.
func (m *NetpalaData) openApplyResolverConfirmation(svc common.SecurityService) {
	ssid := ""
	if current, ok := m.connectedNetwork(); ok {
		ssid = current.SSID
	}

	m.PopupState = 1
	m.confirmAction = confirmApplyResolver
	m.pendingStartUnit = svc.Unit
	m.Confirmation = models.ModelConfirmation(m.Colors, m.Config.KeyBindings)
	m.Confirmation.Message = fmt.Sprintf(
		"Resolve %s through %s?\n\n"+
			"%s is starting either way. This is only about whether "+
			"this machine's DNS queries are sent to it.\n\n"+
			"Declining leaves DNS as it is; you can switch the network over "+
			"later with the DNS key.\n",
		ssid, svc.Name, svc.Name)

	m.Overlay = updateOverlayModel(*m, &m.Confirmation)
}

// securityServiceByUnit finds a unit in the current pane data.
func (m NetpalaData) securityServiceByUnit(unit string) (common.SecurityService, bool) {
	for _, s := range m.SecurityData {
		if s.Unit == unit {
			return s, true
		}
	}
	return common.SecurityService{}, false
}

// setConnectedDNSCmd points the live connection at the local resolver. Used
// when the resolver is switched on from the Security pane, so turning it on
// actually takes effect instead of only arming it for later.
func (m NetpalaData) setConnectedDNSCmd() tea.Cmd {
	target, ok := m.connectedNetwork()
	if !ok || target.DNSMode == common.DNSModeDNSCrypt {
		return nil // nothing connected, or already pointed at it
	}

	provider := common.DNSProviderByIDFor(common.DNSModeDNSCrypt, m.Config.DNS.DnscryptAddresses)

	devicePath := m.wifiDevicePath()
	return dbus.SetDnsCmd(m.Conn, target.Path, devicePath, provider, provider.V4, provider.V6, true)
}

// onConnectionChanged brings the local resolver up when netpala connects to a
// network whose profile asks for it.
//
// This is what makes setting DNSCrypt on an inactive profile meaningful: the
// setting is saved now and the resolver follows when that network is actually
// activated. Only transitions count, so a refresh while already connected does
// not keep re-issuing the start, and the first observation after launch just
// seeds the tracker rather than starting services merely because netpala ran.
func (m *NetpalaData) onConnectionChanged() tea.Cmd {
	current, _ := m.connectedNetwork()

	if !m.connectionTracked {
		m.connectionTracked = true
		m.lastConnectedPath = current.Path
		return nil
	}
	if current.Path == m.lastConnectedPath {
		return nil
	}
	m.lastConnectedPath = current.Path

	if current.DNSMode != common.DNSModeDNSCrypt {
		return nil
	}
	return m.startDNSServiceCmd()
}

// stopWouldBreakDNS reports whether stopping this unit would leave the live
// connection resolving through something that is no longer there.
//
// Saved profiles that are not connected do not count: their resolver is
// started again by onConnectionChanged when they are next activated.
func (m NetpalaData) stopWouldBreakDNS(svc common.SecurityService) bool {
	if !svc.ProvidesDNS || !svc.Active {
		return false
	}
	// The profile is only half the answer. resolv.conf can be pointed at a
	// local resolver by something outside NetworkManager entirely, in which
	// case the profile still reads "dhcp" while every lookup on the machine
	// goes through this unit. Ask what is actually resolving.
	if m.resolverIsInUse() {
		return true
	}
	current, ok := m.connectedNetwork()
	return ok && current.DNSMode == common.DNSModeDNSCrypt
}

// resolverIsInUse reports whether the local resolver is one of the servers the
// system is currently sending queries to.
//
// Matched against the addresses the resolver is configured to listen on, not
// against "any loopback address": a machine can be resolving through
// systemd-resolved on 127.0.0.53 while this unit listens on 127.0.0.1, and
// stopping it then breaks nothing. Any overlap counts, because a resolver
// listed at all is in the query path.
func (m NetpalaData) resolverIsInUse() bool {
	if m.Config == nil || len(m.EffectiveDNS) == 0 {
		return false
	}
	listening := make(map[string]struct{}, len(m.Config.DNS.DnscryptAddresses))
	for _, a := range m.Config.DNS.DnscryptAddresses {
		listening[a] = struct{}{}
	}
	for _, e := range m.EffectiveDNS {
		if _, ok := listening[e]; ok {
			return true
		}
	}
	return false
}

// dnsIsOverridden reports whether resolv.conf is being driven by something
// other than NetworkManager, which means changing the connection profile will
// not move DNS and netpala cannot clear the way before stopping a resolver.
func (m NetpalaData) dnsIsOverridden() bool {
	effective := m.EffectiveDNS
	if len(effective) == 0 {
		return false
	}
	applied := m.AppliedDNS
	if len(applied) == 0 {
		return false // nothing to compare against; assume NM is in charge
	}

	have := make(map[string]struct{}, len(applied))
	for _, a := range applied {
		have[a] = struct{}{}
	}
	for _, e := range effective {
		if _, ok := have[e]; !ok {
			return true
		}
	}
	return false
}

// openDnsPickerForStop asks where DNS should go before the resolver is taken
// away, so there is no window where resolv.conf points at a dead listener.
// The unit is stopped only once a replacement has been applied.
func (m *NetpalaData) openDnsPickerForStop(svc common.SecurityService) {
	network, _ := m.connectedNetwork()
	target := common.DNSTargetFromNetwork(network)
	m.DnsTarget = target
	m.pendingStopUnit = svc.Unit

	m.DnsForm = models.ModelDnsSelectFor(m.Colors, m.Config.KeyBindings,
		m.Config.DNS.DnscryptAddresses, target)

	if m.dnsIsOverridden() {
		// Changing the profile will not move resolv.conf, so promising a clean
		// hand-off would be a lie. Say what netpala can and cannot do.
		m.DnsForm.Notice = fmt.Sprintf(
			"%s answers DNS, but resolv.conf is set outside NetworkManager - "+
				"changing this profile will not move it. Stopping anyway will break lookups.",
			svc.Name)
	} else {
		m.DnsForm.Notice = fmt.Sprintf("Switching %s off - pick DNS for %s first", svc.Name, target.Label)
	}
	// Start on DHCP rather than the current DNSCrypt selection: the point of
	// this popup is to move off it.
	m.DnsForm.SelectProvider(common.DNSModeDHCP, nil)

	m.PopupState = 3
	m.Overlay = updateOverlayModel(*m, &m.DnsForm)
}

// scannedUnderCursor is the SSID the cursor is on in New Networks, or "" if it
// is somewhere else. Read before a scan replaces the list.
func (m *NetpalaData) scannedUnderCursor() string {
	if m.selectedBox != common.PaneScanned {
		return ""
	}
	if m.SelectedEntry < 0 || m.SelectedEntry >= len(m.ScannedNetworks) {
		return ""
	}
	return m.ScannedNetworks[m.SelectedEntry].SSID
}

// keepCursorOn points the cursor back at an SSID after the list has been
// replaced. A network that has gone leaves the cursor where it was, which
// clampSelection then brings inside the new length.
func (m *NetpalaData) keepCursorOn(ssid string) {
	if ssid == "" || m.selectedBox != common.PaneScanned {
		return
	}
	for i, n := range m.ScannedNetworks {
		if n.SSID == ssid {
			m.SelectedEntry = i
			return
		}
	}
}

// freshEapForm builds the EAP form sized for the terminal it is about to be
// drawn in.
//
// A new one each time it is opened, rather than the one built at startup being
// filled in again: a form that has been used holds what was typed into it, and
// the two uses now carry different things -- a profile's stored identity has no
// business appearing in the form for joining some other network. The window
// size has to be handed over by hand, since the message that would have
// carried it arrived before this form existed.
//
// The command it returns is the form's own: the size message is what starts
// the cursor blinking, and dropping it leaves a field that looks dead until
// the first keypress.
func (m NetpalaData) freshEapForm() (models.WpaEapForm, tea.Cmd) {
	form := models.ModelWpaEapForm(m.Colors)
	sized, cmd := form.Update(tea.WindowSizeMsg{Width: m.Width, Height: m.Height})
	return sized.(models.WpaEapForm), cmd
}

// wifiDevicePath is the device a profile would be re-activated on, or "/" --
// NetworkManager's "no particular device" -- when there is none.
//
// Every writer that re-activates needs it, and the credential editors were
// about to be the third and fourth place to spell it out. The DNS and MAC
// pickers fold their own Connected check into the same lines and are left as
// they are; the flag they pass alongside already decides whether the path is
// used at all.
func (m NetpalaData) wifiDevicePath() godbus.ObjectPath {
	if len(m.DeviceData) > 0 {
		return m.DeviceData[0].Path
	}
	return godbus.ObjectPath("/")
}

// deviceIface is the kernel name of a device netpala is showing, or "" when
// the path belongs to something else.
//
// NetworkManager's signals carry an object path and nothing legible, and
// netpala only shows wireless devices -- a signal about an ethernet port or a
// p2p device reaches the same handler. An empty answer is how a message about a
// device that is not on screen is told apart from one that is.
func (m NetpalaData) deviceIface(path godbus.ObjectPath) string {
	for _, d := range m.DeviceData {
		if d.Path == path {
			return d.Name
		}
	}
	return ""
}

// openSecretEdit puts the password popup in front of a saved profile.
func (m *NetpalaData) openSecretEdit(target common.KnownNetwork) {
	m.EditTarget = target
	m.PasswordForm = models.ModelPasswordInput(m.Colors)
	m.PasswordForm.SSID = target.SSID
	m.PasswordForm.Target = target
	m.PasswordForm.Password.Focus()

	m.PopupState = 2
	m.Overlay = updateOverlayModel(*m, &m.PasswordForm)
}

// clampSelection keeps the cursor inside the pane after a refresh shrinks it,
// and moves off a pane that has just been hidden.
func (m *NetpalaData) clampSelection() {
	visible := false
	for _, p := range m.visiblePanes() {
		if p == m.selectedBox {
			visible = true
			break
		}
	}
	if !visible {
		m.selectedBox = common.PaneKnown
		m.SelectedEntry = 0
		return
	}
	if limit := m.paneEntryCount(m.selectedBox); m.SelectedEntry > limit-1 {
		m.SelectedEntry = max(limit-1, 0)
	}
}

func (m *NetpalaData) FilterKnownFromScanned() {
	// Create a map of known SSIDs for fast lookups (more efficient than a nested loop)
	knownSSIDs := make(map[string]struct{})
	for _, known := range m.KnownNetworks {
		knownSSIDs[known.SSID] = struct{}{}
	}

	// Build a new slice containing only the networks we want to keep.
	// This is more efficient than deleting elements from the slice in-place.
	var filteredScanned []common.ScannedNetwork
	for _, scanned := range m.ScannedNetworks {
		if _, exists := knownSSIDs[scanned.SSID]; !exists {
			filteredScanned = append(filteredScanned, scanned)
		}
	}
	m.ScannedNetworks = filteredScanned
}

func NetpalaModel() NetpalaData {
	Conn, err := godbus.SystemBus()
	if err != nil {
		return NetpalaData{Err: fmt.Errorf("failed to Connect to D-Bus: %w", err)}
	}

	sigChan := make(chan *godbus.Signal, 10)
	Conn.Signal(sigChan)

	rules := []string{
		"type='signal',interface='org.freedesktop.DBus.Properties',member='PropertiesChanged'",
		"type='signal',interface='org.freedesktop.NetworkManager.Device',member='StateChanged'",
		"type='signal',interface='org.freedesktop.NetworkManager',member='DeviceAdded'",
		"type='signal',interface='org.freedesktop.NetworkManager',member='DeviceRemoved'",
		"type='signal',interface='org.freedesktop.NetworkManager.Settings',member='NewConnection'",
		"type='signal',interface='org.freedesktop.NetworkManager.Settings',member='ConnectionRemoved'",
		"type='signal',interface='org.freedesktop.NetworkManager.Device.Wireless',member='AccessPointAdded'",
		"type='signal',interface='org.freedesktop.NetworkManager.Device.Wireless',member='AccessPointRemoved'",
	}
	busObject := Conn.BusObject()
	for _, rule := range rules {
		call := busObject.Call("org.freedesktop.DBus.AddMatch", 0, rule)
		if call.Err != nil {
			err = fmt.Errorf("could not add match rule '%s': %w", rule, call.Err)
			break
		}
	}

	// Load configuration
	cfg, _ := config.Load()
	keyMap := config.NewAppKeyMap(cfg)

	// Ten seconds. The third argument is a time.Duration, so a bare 10 is ten
	// nanoseconds and every alert dies on the first 100ms tick.
	alert := bubbleup.NewAlertModel(40, true, 10*time.Second)

	// Read once: it is a file on disk that only changes with a NetworkManager
	// reload, and the picker needs it every time it opens.
	nmMacDefault := network.WifiMACDefault()

	// Registered here rather than in Init so that it is listening before the
	// first refresh can provoke an activation. A failure is not fatal and does
	// not overwrite an earlier one: losing the agent costs the recovery path
	// for a failed association, not the program.
	agent, agentErr := dbus.NewSecretAgent(Conn)
	if agentErr != nil && err == nil {
		err = agentErr
	}

	return NetpalaData{
		Conn:        Conn,
		Err:         err,
		DBusSignals: sigChan,
		Alert:       *alert,
		Agent:       agent,

		DeviceData:      []common.Device{},
		VpnData:         []common.VpnConnection{},
		SecurityData:    []common.SecurityService{},
		KnownNetworks:   []common.KnownNetwork{},
		ScannedNetworks: []common.ScannedNetwork{},

		Tables:    models.TablesModel{},
		StatusBar: models.ModelStatusBar(keyMap, cfg.Colors),

		NMMacDefault: nmMacDefault,

		PasswordForm: models.ModelPasswordInput(cfg.Colors),
		Form:         models.ModelWpaEapForm(cfg.Colors),
		DnsForm:      models.ModelDnsSelect(cfg.Colors, cfg.KeyBindings, cfg.DNS.DnscryptAddresses),
		MacForm:      models.ModelMacSelect(cfg.Colors, cfg.KeyBindings, nmMacDefault),
		VpnForm:      models.ModelVpnImport(cfg.Colors, cfg.KeyBindings),
		Overlay: overlay.Model{
			XPosition: overlay.Left,
			YPosition: overlay.Center,
			XOffset:   0,
			YOffset:   0,
		},

		PopupState:          -1,
		InitialLoadComplete: false,

		Config: cfg,
		KeyMap: keyMap,
		Colors: cfg.Colors,
	}
}

func (m NetpalaData) Init() tea.Cmd {
	return tea.Batch(
		m.Alert.Init(),
		loadInitialData(m.Conn, m.Config.Security.Services, m.Config.VPN.Providers),
		dbus.RefreshTicker(),
		dbus.WaitForDBusSignal(m.Conn, m.DBusSignals),
	)
}

// Update forwards every message to the alert model before doing anything else,
// then runs the real logic.
//
// The alert fade is driven by a 100ms tick that the alert model re-arms only
// when it is handed one, so a branch that returns without forwarding stops the
// fade for good - and nothing ever restarts it. Every popup did exactly that,
// which meant the first picker a user opened left all later alerts stuck at
// their initial dim blend, unreadable against the background.
func (m NetpalaData) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	updatedAlert, alertCmd := m.Alert.Update(msg)
	m.Alert = updatedAlert.(bubbleup.AlertModel)

	next, cmd := m.update(msg)
	if alertCmd == nil {
		return next, cmd
	}
	if cmd == nil {
		return next, alertCmd
	}
	return next, tea.Batch(cmd, alertCmd)
}

func (m NetpalaData) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	// Data refreshes describe the world, not the popup, so they are applied
	// whether or not one is open. Leaving them to the popup dispatch meant
	// every popup's default branch forwarded them into a form that ignores
	// them - the table went stale, and because the KnownNetworksUpdateMsg
	// handler is what re-arms the D-Bus signal listener, swallowing one also
	// killed automatic refreshes until netpala was restarted.
	if next, dataCmd, handled := m.handleDataMsg(msg); handled {
		return next, dataCmd
	}

	switch m.PopupState {
	case 0:
		// Handle the EAP form popup state
		switch msg := msg.(type) {
		case common.ExitFormMsg:
			// Backing out of an edit lets go of what was being edited, so a
			// late answer from the bus cannot reopen the form behind it.
			m.EditTarget = common.KnownNetwork{}
			m.PopupState = -1
			// The command a fresh form returns starts its cursor blinking, and
			// this one is not on screen: it is the one the next open will find.
			m.Form, _ = m.freshEapForm()
			return m, nil
		case common.SubmitEapEditMsg:
			target := m.EditTarget
			m.EditTarget = common.KnownNetwork{}
			m.PopupState = -1
			m.Form, _ = m.freshEapForm()

			if msg.Path != target.Path {
				return m, nil
			}
			return m, dbus.UpdateEapCmd(m.Conn, target.Path, m.wifiDevicePath(),
				msg.Config, target.Connected)

		case common.SubmitEapFormMsg:
			m.SelectedEntry = 0
			m.PopupState = -1
			var formCmd tea.Cmd
			m.Form, formCmd = m.freshEapForm()

			// Get the Wi-Fi device to connect with
			if len(m.DeviceData) == 0 {
				return m, func() tea.Msg {
					return common.ErrMsg{Err: fmt.Errorf("no wifi device found to connect with")}
				}
			}
			wifiDevice := m.DeviceData[0]

			// Add the EAP connection config from the message
			// and combine it with the form's init command.
			eapCmd := dbus.AddAndConnectEAPCmd(m.Conn, msg.Config, wifiDevice.Path)
			return m, tea.Batch(formCmd, eapCmd)
		}

		var newForm tea.Model
		newForm, cmd = m.Form.Update(msg)
		m.Form = newForm.(models.WpaEapForm)
		return m, cmd
	case 1:
		// Handle the confirmation popup state
		switch msg := msg.(type) {
		case common.SubmitConfirmationMsg:
			m.PopupState = -1                                                         // Exit popup
			m.Confirmation = models.ModelConfirmation(m.Colors, m.Config.KeyBindings) // Reset

			action := m.confirmAction
			unit := m.pendingStartUnit
			m.pendingStartUnit = ""

			// Nothing here arms a listener: the one from Init re-arms itself
			// and has been waiting throughout, popup or no popup. These paths
			// used to attach one to every answer, which left another reader
			// parked on the channel each time a prompt was answered.

			// Declining this one is an answer rather than an abort: the unit
			// starts either way, and "no" only means DNS stays where it is.
			// Handled before the general cancel path for that reason.
			if action == confirmApplyResolver {
				svc, ok := m.securityServiceByUnit(unit)
				if !ok || svc.Active {
					return m, nil
				}
				if msg.Value {
					return m, m.toggleSecurityWithResolverCmd(svc)
				}
				return m, m.toggleSecurityCmd(svc)
			}

			if !msg.Value { // User cancelled
				return m, nil
			}

			switch action {
			case confirmStartService:
				// Re-read the unit rather than trusting what was on screen:
				// a refresh may have landed, or it may have been started from
				// systemctl while the prompt was up, in which case toggling
				// now would stop the very thing being consented to.
				svc, ok := m.securityServiceByUnit(unit)
				if !ok || svc.Active {
					return m, nil
				}
				// Consent covered starting it. If it also answers DNS, whether
				// this machine should resolve through it is a second question,
				// so it gets a second prompt rather than being folded into the
				// first one's "yes".
				if m.shouldAskApplyResolver(svc) {
					m.openApplyResolverConfirmation(svc)
					return m, nil
				}
				return m, m.toggleSecurityCmd(svc)

			case confirmDeleteVpn:
				target := m.VpnTarget
				m.VpnTarget = common.VpnConnection{}
				// Deleting a live VPN is allowed; NetworkManager tears the
				// tunnel down as part of removing the profile. The Wi-Fi
				// connection underneath it is untouched either way.
				return m, dbus.DeleteConnectionCmd(m.Conn, target.Path)

			default: // confirmDeleteNetwork
				target := m.NetworkTarget
				m.NetworkTarget = common.KnownNetwork{}
				return m, dbus.DeleteConnectionCmd(m.Conn, target.Path)
			}

		default: // If it's not a SubmitConfirmationMsg...
			// Forward the *original* message down to the confirmation model
			var newConfirmation tea.Model
			newConfirmation, cmd = m.Confirmation.Update(msg)
			m.Confirmation = newConfirmation.(models.Confirmation)
			// Return the confirmation model and any command it produced
			return m, cmd
		}
	case 2:
		// Handle the password popup state
		switch msg := msg.(type) {
		case common.ExitFormMsg:
			// A prompt NetworkManager is waiting on has to be answered even
			// when the answer is "no". Escaping out of it without telling the
			// agent would leave the GetSecrets call open until it times out,
			// and the activation hanging behind it.
			if id := m.PasswordForm.RequestID; id != "" {
				m.Agent.Cancel(id)
			}
			// The password popup, so that is what is reset: it carries the
			// profile being edited, and one left behind would put the next
			// connect prompt in edit mode.
			m.EditTarget = common.KnownNetwork{}
			m.PopupState = -1
			m.PasswordForm = models.ModelPasswordInput(m.Colors)
			return m, nil

		case common.SubmitAgentSecretMsg:
			// Handed straight to the agent rather than written anywhere: the
			// activation this belongs to is already in flight inside
			// NetworkManager, and answering the call is what lets it carry on.
			// NetworkManager saves the key into the profile itself if the
			// connection comes up, so there is nothing here to store.
			m.PopupState = -1
			m.PasswordForm = models.ModelPasswordInput(m.Colors)
			m.Agent.Answer(msg.ID, msg.Value)
			return m, nil
		case common.SubmitSecretEditMsg:
			// The profile the popup was opened on, not the row under the
			// cursor: a refresh can have moved the list while it was up.
			target := m.EditTarget
			m.EditTarget = common.KnownNetwork{}
			m.PopupState = -1
			m.PasswordForm = models.ModelPasswordInput(m.Colors)

			if msg.Path != target.Path {
				// Not the profile this popup belongs to. Nothing is written
				// rather than guessing which of the two was meant.
				return m, nil
			}
			return m, dbus.UpdateSecretCmd(m.Conn, target.Path, m.wifiDevicePath(),
				msg.Value, target.Connected)

		case common.SubmitPasswordMsg:
			m.PopupState = -1                                    // Exit popup
			m.PasswordForm = models.ModelPasswordInput(m.Colors) // Reset

			if len(m.DeviceData) == 0 {
				return m, func() tea.Msg {
					return common.ErrMsg{Err: fmt.Errorf("no wifi device found")}
				}
			}

			wifiDevice := m.DeviceData[0]
			// Use the stored network to Connect, not the current selection
			return m, dbus.AddAndConnectToNetworkCmd(m.Conn, m.SelectedNetwork, msg.Value, wifiDevice.Path)

		default: // If it's not a SubmitConfirmationMsg...
			// Forward the *original* message down to the confirmation model
			var newPasswordInput tea.Model
			newPasswordInput, cmd = m.PasswordForm.Update(msg)
			m.PasswordForm = newPasswordInput.(models.PasswordInput)
			// Return the confirmation model and any command it produced
			return m, cmd
		}
	case 3:
		// Handle the DNS provider picker
		switch msg := msg.(type) {
		case common.ExitFormMsg:
			m.PopupState = -1
			m.DnsForm = models.ModelDnsSelect(m.Colors, m.Config.KeyBindings, m.Config.DNS.DnscryptAddresses)

			// Backing out of "pick a replacement" means the resolver stays up.
			// Stopping it anyway is the exact outage this flow exists to avoid.
			m.pendingStopUnit = ""
			return m, nil

		case common.SubmitDnsMsg:
			m.PopupState = -1
			target := m.DnsTarget
			m.DnsForm = models.ModelDnsSelect(m.Colors, m.Config.KeyBindings, m.Config.DNS.DnscryptAddresses)

			// Resolve against the configured list, not the package defaults, so
			// a DNSCrypt proxy on a non-default address is honoured.
			provider := common.DNSProviderByIDFor(msg.ProviderID, m.Config.DNS.DnscryptAddresses)
			v4, v6 := provider.V4, provider.V6
			if provider.ID == common.DNSModeCustom {
				parsedV4, parsedV6, err := common.ParseDNSServers(msg.Custom)
				if err != nil {
					return m, func() tea.Msg { return common.ErrMsg{Err: err} }
				}
				v4, v6 = parsedV4, parsedV6
			}

			// Only re-activate when this profile is the live connection. A VPN
			// is cycled through its own active connection rather than on a
			// device, so the two take different commands.
			var setDns tea.Cmd
			if target.IsVPN {
				setDns = dbus.SetVpnDnsCmd(m.Conn, target.Path, target.ActivePath,
					provider, v4, v6, target.Connected)
			} else {
				devicePath := godbus.ObjectPath("/")
				if target.Connected && len(m.DeviceData) > 0 {
					devicePath = m.DeviceData[0].Path
				}
				setDns = dbus.SetDnsCmd(m.Conn, target.Path, devicePath, provider, v4, v6, target.Connected)
			}

			// Choosing DNSCrypt for the live connection also brings up the
			// resolver that has to answer those queries. For a profile that is
			// not connected the setting is saved but the resolver is left
			// alone - it comes up when that network is activated.
			if provider.ID == common.DNSModeDNSCrypt && target.Connected {
				// Picking DNSCrypt while being asked to move off it means the
				// user changed their mind; abandon the pending stop.
				m.pendingStopUnit = ""

				if start := m.startDNSServiceCmd(); start != nil {
					// Sequence, not Batch: the resolver has to be listening
					// before resolv.conf starts pointing at it.
					return m, tea.Sequence(start, setDns)
				}
				return m, setDns
			}

			// A replacement was chosen for a resolver that is on its way out.
			// Apply the new DNS first, then stop the unit, so there is never a
			// moment where resolv.conf points at a listener that has gone.
			if m.pendingStopUnit != "" {
				unit := m.pendingStopUnit
				m.pendingStopUnit = ""

				for _, svc := range m.SecurityData {
					if svc.Unit == unit && svc.Active {
						stop := dbus.ToggleSecurityServiceCmd(m.Conn, svc, m.Config.Security.Services)
						return m, tea.Sequence(setDns, stop)
					}
				}
			}

			return m, setDns

		default:
			var newDnsForm tea.Model
			newDnsForm, cmd = m.DnsForm.Update(msg)
			m.DnsForm = newDnsForm.(models.DnsSelect)
			return m, cmd
		}
	case 4:
		// Handle the MAC address picker
		switch msg := msg.(type) {
		case common.ExitFormMsg:
			m.PopupState = -1
			m.MacForm = models.ModelMacSelect(m.Colors, m.Config.KeyBindings, m.NMMacDefault)
			return m, nil

		case common.SubmitMacMsg:
			m.PopupState = -1
			target := m.MacTarget
			m.MacForm = models.ModelMacSelect(m.Colors, m.Config.KeyBindings, m.NMMacDefault)

			// The address is chosen when the interface associates, so the
			// connection has to be rebuilt for a change to take effect.
			devicePath := godbus.ObjectPath("/")
			if target.Connected && len(m.DeviceData) > 0 {
				devicePath = m.DeviceData[0].Path
			}
			return m, dbus.SetMacCmd(m.Conn, target.Path, devicePath,
				msg.ModeID, msg.Explicit, target.Connected)

		default:
			var newMacForm tea.Model
			newMacForm, cmd = m.MacForm.Update(msg)
			m.MacForm = newMacForm.(models.MacSelect)
			return m, cmd
		}
	case 6:
		// Handle the help popup. Read-only: anything that reads as "done"
		// closes it, and nothing else does anything.
		if _, done := msg.(common.ExitFormMsg); done {
			m.PopupState = -1
			return m, nil
		}
		var newHelp tea.Model
		newHelp, cmd = m.HelpForm.Update(msg)
		m.HelpForm = newHelp.(models.HelpPopup)
		return m, cmd

	case 5:
		// Handle the WireGuard import popup
		switch msg := msg.(type) {
		case common.ExitFormMsg:
			m.PopupState = -1
			m.VpnForm = models.ModelVpnImport(m.Colors, m.Config.KeyBindings)
			return m, nil

		case common.SubmitVpnImportMsg:
			m.PopupState = -1
			m.VpnForm = models.ModelVpnImport(m.Colors, m.Config.KeyBindings)

			// The name is already taken by another profile. NetworkManager
			// would accept the duplicate and leave two identical-looking rows
			// fighting over one interface, so refuse it here where the reason
			// can still be explained.
			if m.vpnNameTaken(msg.ID) {
				return m, func() tea.Msg {
					return common.ErrMsg{Err: fmt.Errorf(
						"a VPN connection called %q already exists; rename the file or delete that profile first", msg.ID)}
				}
			}
			return m, dbus.AddWireGuardCmd(m.Conn, msg.Config, msg.ID, msg.Ifname)

		default:
			var newVpnForm tea.Model
			newVpnForm, cmd = m.VpnForm.Update(msg)
			m.VpnForm = newVpnForm.(models.VpnImport)
			return m, cmd
		}
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		var cmds []tea.Cmd

		m.Width = msg.Width
		m.Height = msg.Height

		var formCmd tea.Cmd
		var newForm tea.Model
		newForm, formCmd = m.Form.Update(msg)
		m.Form = newForm.(models.WpaEapForm)
		cmds = append(cmds, formCmd)

		var statusCmd tea.Cmd
		var newStatus tea.Model
		newStatus, statusCmd = m.StatusBar.Update(msg)
		m.StatusBar = newStatus.(models.StatusBarData)
		cmds = append(cmds, statusCmd)

		return m, tea.Batch(cmds...)

	case tea.KeyMsg:
		keyStr := msg.String()

		// Quit action
		if m.Config.KeyBindings.Quit.Matches(keyStr) {
			m.Conn.RemoveSignal(m.DBusSignals)
			m.Conn.Close()
			return m, tea.Quit
		}

		// Scan action
		if m.Config.KeyBindings.Scan.Matches(keyStr) {
			var cmds []tea.Cmd
			cmds = append(cmds, dbus.RequestScan(m.Conn))
			cmds = append(cmds, func() tea.Msg {
				return common.KnownNetworksUpdateMsg(network.GetKnownNetworks(m.Conn))
			})
			return m, tea.Batch(cmds...)
		}

		// Up navigation
		if m.Config.KeyBindings.Up.Matches(keyStr) {
			if m.SelectedEntry > 0 {
				m.SelectedEntry--
			}
			return m, nil
		}

		// Down navigation
		if m.Config.KeyBindings.Down.Matches(keyStr) {
			if m.SelectedEntry < m.paneEntryCount(m.selectedBox)-1 {
				m.SelectedEntry++
			}
			return m, nil
		}

		// Previous pane navigation
		if m.Config.KeyBindings.PrevPane.Matches(keyStr) {
			m.stepPane(-1)
			return m, nil
		}

		// Next pane navigation
		if m.Config.KeyBindings.NextPane.Matches(keyStr) {
			m.stepPane(1)
			return m, nil
		}

		// Select/Connect action
		if m.Config.KeyBindings.Select.Matches(keyStr) {
			if m.selectedBox == common.PaneKnown && len(m.KnownNetworks) > 0 && len(m.DeviceData) > 0 {
				// Connect to known network
				selectedNetwork := m.KnownNetworks[m.SelectedEntry]
				wifiDevice := m.DeviceData[0]
				return m, dbus.ConnectToNetworkCmd(m.Conn, selectedNetwork.Path, wifiDevice.Path)
			} else if m.selectedBox == common.PaneScanned && len(m.ScannedNetworks) > 0 && len(m.DeviceData) > 0 {
				// Store the selected network before entering typing mode
				m.SelectedNetwork = m.ScannedNetworks[m.SelectedEntry]

				switch common.MechanismFor(m.SelectedNetwork.Security) {
				case common.SecurityEAP:
					var formCmd tea.Cmd
					m.Form, formCmd = m.freshEapForm()
					m.Form.SSIDSelected = m.SelectedNetwork.SSID
					m.Form.APSelected = string(m.SelectedNetwork.Path)
					m.PopupState = 0

					m.Overlay = updateOverlayModel(m, &m.Form)
					return m, formCmd
				case common.SecurityOpen, common.SecurityOWE:
					// Nothing to ask for: an open network has no key, and OWE
					// derives one per association without a shared secret.
					wifiDevice := m.DeviceData[0]
					return m, dbus.AddAndConnectToNetworkCmd(m.Conn, m.SelectedNetwork, "", wifiDevice.Path)
				case common.SecurityWEP:
					// Said rather than attempted. netpala cannot build a WEP
					// profile, and asking for the key and then saving one that
					// cannot work is a worse answer than this one.
					return m, m.Alert.NewAlertCmd(bubbleup.WarnKey,
						"WEP is not supported. Use nmcli to add this network.")
				default:
					// PSK or SAE, which is most of them.
					m.PopupState = 2
					m.PasswordForm.Password.Focus()

					m.Overlay = updateOverlayModel(m, &m.PasswordForm)
					return m, nil
				}
			} else if m.selectedBox == common.PaneVPN && len(m.VpnData) > 0 {
				selectedVpn := m.VpnData[m.SelectedEntry]
				if selectedVpn.Kind == common.VpnKindDaemon {
					return m, dbus.ToggleVpnProviderCmd(m.Conn, selectedVpn, !selectedVpn.Connected)
				}
				return m, dbus.ToggleVpnCmd(m.Conn, selectedVpn.Path, selectedVpn.ActivePath, !selectedVpn.Connected)
			} else if m.selectedBox == common.PaneSecurity && len(m.SecurityData) > 0 {
				// Toggle a systemd unit (Tor, DNSCrypt, ...)
				selectedSvc := m.SecurityData[m.SelectedEntry]

				// Stopping the resolver the live connection is using would
				// leave resolv.conf pointing at nothing. Rather than warn and
				// let it happen, ask where DNS should go instead and stop the
				// resolver only once the connection has been moved off it.
				if m.stopWouldBreakDNS(selectedSvc) {
					m.openDnsPickerForStop(selectedSvc)
					return m, nil
				}

				// Some services change what leaves the machine, which is not
				// visible from the pane once they are running. Starting one
				// asks first; stopping never does.
				if !selectedSvc.Active && selectedSvc.Confirm != "" {
					m.openStartConfirmation(selectedSvc)
					return m, nil
				}

				// Starting the local resolver can also move every DNS query on
				// the machine. That is a bigger thing than the keypress said,
				// so it is asked rather than assumed.
				if m.shouldAskApplyResolver(selectedSvc) {
					m.openApplyResolverConfirmation(selectedSvc)
					return m, nil
				}

				return m, m.toggleSecurityCmd(selectedSvc)
			} else if m.selectedBox == common.PaneDevice && len(m.DeviceData) > 0 {
				// Enable/Disable Wifi Card
				return m, dbus.ToggleWifiCmd(m.Conn, !m.DeviceData[0].Powered)
			}
		}

		// Reset the wireless device
		//
		// Device pane only. It acts on hardware rather than on a row, and a
		// key that silently did something to the adapter while the cursor was
		// on a saved profile would be worse than one that is not there.
		if m.Config.KeyBindings.ResetDevice.Matches(keyStr) {
			if m.selectedBox == common.PaneDevice && len(m.DeviceData) > 0 {
				dev := m.DeviceData[0]
				return m, dbus.ResetDeviceCmd(m.Conn, dev.Path, dev.Name, dev.State)
			}
		}

		// Remove/Delete action
		if m.Config.KeyBindings.Remove.Matches(keyStr) {
			if m.selectedBox == common.PaneKnown && len(m.KnownNetworks) > 0 {
				// Delete known network
				m.NetworkTarget = m.KnownNetworks[m.SelectedEntry]
				m.PopupState = 1
				m.confirmAction = confirmDeleteNetwork
				m.Confirmation = models.ModelConfirmation(m.Colors, m.Config.KeyBindings)
				m.Confirmation.Message = fmt.Sprintf("Are you sure you want to delete the known network '%s'?\n", m.NetworkTarget.SSID)

				m.Overlay = updateOverlayModel(m, &m.Confirmation)
				return m, nil
			} else if m.selectedBox == common.PaneVPN && len(m.VpnData) > 0 {
				// A vendor daemon is not netpala's to delete: removing it
				// means uninstalling a package.
				target := m.VpnData[m.SelectedEntry]
				if target.Kind == common.VpnKindDaemon {
					return m, m.notForDaemonsCmd("delete", target)
				}
				m.openDeleteVpnConfirmation(target)
				return m, nil
			}
		}

		// Toggle Auto-Connect action (known networks and VPN profiles)
		if m.Config.KeyBindings.ToggleAutoConnect.Matches(keyStr) {
			if m.selectedBox == common.PaneKnown && len(m.KnownNetworks) > 0 {
				selectedNetwork := m.KnownNetworks[m.SelectedEntry]
				return m, dbus.ToggleAutoConnectCmd(m.Conn, selectedNetwork.Path, selectedNetwork.AutoConnect)
			} else if m.selectedBox == common.PaneVPN && len(m.VpnData) > 0 {
				selectedVpn := m.VpnData[m.SelectedEntry]
				if selectedVpn.Kind == common.VpnKindDaemon {
					// Whether a vendor daemon reconnects on boot is its own
					// setting, kept in its own config; there is no
					// NetworkManager profile with an autoconnect flag.
					return m, m.notForDaemonsCmd("set auto-connect on", selectedVpn)
				}
				return m, dbus.ToggleVpnAutoConnectCmd(m.Conn, selectedVpn.Path, selectedVpn.AutoConnect)
			}
		}

		// Toggle Hidden action (only for known networks)
		if m.Config.KeyBindings.ToggleHidden.Matches(keyStr) {
			if m.selectedBox == common.PaneKnown && len(m.KnownNetworks) > 0 {
				selectedNetwork := m.KnownNetworks[m.SelectedEntry]
				return m, dbus.ToggleHiddenCmd(m.Conn, selectedNetwork.Path, selectedNetwork.Hidden)
			}
		}

		// DNS provider switcher. A VPN profile carries its own resolvers, and
		// while the tunnel is up those are what the machine uses - so the
		// picker has to reach them too, not just the network underneath.
		if m.Config.KeyBindings.SetDns.Matches(keyStr) {
			var target common.DNSTarget
			switch {
			case m.selectedBox == common.PaneKnown && len(m.KnownNetworks) > 0:
				target = common.DNSTargetFromNetwork(m.KnownNetworks[m.SelectedEntry])
			case m.selectedBox == common.PaneVPN && len(m.VpnData) > 0:
				selected := m.VpnData[m.SelectedEntry]
				if selected.Kind == common.VpnKindDaemon {
					// The provider sets its own resolvers from inside its
					// daemon. There is no profile here to rewrite.
					return m, m.notForDaemonsCmd("change DNS on", selected)
				}
				target = common.DNSTargetFromVpn(selected)
			default:
				return m, nil
			}
			m.DnsTarget = target

			m.DnsForm = models.ModelDnsSelectFor(m.Colors, m.Config.KeyBindings,
				m.Config.DNS.DnscryptAddresses, target)
			m.DnsForm.SelectProvider(target.Mode, target.Servers)

			// If the profile already uses DNSCrypt, check the proxy is up
			// before the user has a chance to re-apply it.
			probeCmd := m.DnsForm.ProbeCmdIfNeeded()

			m.PopupState = 3
			m.Overlay = updateOverlayModel(m, &m.DnsForm)
			return m, probeCmd
		}

		// The keys the status bar has no room for live in the help popup, so
		// this one has to work from every pane.
		if m.Config.KeyBindings.Help.Matches(keyStr) {
			m.HelpForm = models.ModelHelpPopup(m.selectedBox, m.KeyMap, m.Colors)
			m.PopupState = 6
			m.Overlay = updateOverlayModel(m, &m.HelpForm)
			return m, nil
		}

		// Import a WireGuard config. Works from any pane on purpose: the VPN
		// pane hides itself while it is empty, which is exactly the situation
		// someone importing their first tunnel is in.
		if m.Config.KeyBindings.ImportVpn.Matches(keyStr) {
			m.VpnForm = models.ModelVpnImport(m.Colors, m.Config.KeyBindings)
			m.PopupState = 5
			m.Overlay = updateOverlayModel(m, &m.VpnForm)
			return m, m.VpnForm.Init()
		}

		// MAC address switcher (only for known networks)
		// Edit the credentials of a saved profile
		if m.Config.KeyBindings.Edit.Matches(keyStr) {
			if m.selectedBox == common.PaneKnown && len(m.KnownNetworks) > 0 {
				target := m.KnownNetworks[m.SelectedEntry]

				switch common.MechanismFor(target.Security) {
				case common.SecurityEAP:
					// The form opens on what the profile holds, and that is a
					// read off the bus, so the popup waits for the answer.
					m.EditTarget = target
					return m, dbus.LoadEapProfileCmd(m.Conn, target.Path, target.SSID)
				case common.SecurityOpen, common.SecurityOWE:
					return m, m.Alert.NewAlertCmd(bubbleup.InfoKey,
						target.SSID+" has no password to change.")
				case common.SecurityWEP:
					// Consistent with joining one: netpala does not write WEP
					// keys, so it does not offer to change them either.
					return m, m.Alert.NewAlertCmd(bubbleup.WarnKey,
						"WEP is not supported. Use nmcli to change this key.")
				default:
					m.openSecretEdit(target)
					return m, nil
				}
			}
		}

		if m.Config.KeyBindings.SetMac.Matches(keyStr) {
			if m.selectedBox == common.PaneKnown && len(m.KnownNetworks) > 0 {
				m.MacTarget = m.KnownNetworks[m.SelectedEntry]

				m.MacForm = models.ModelMacSelect(m.Colors, m.Config.KeyBindings, m.NMMacDefault)
				m.MacForm.SSID = m.MacTarget.SSID
				m.MacForm.SelectMode(m.MacTarget.MACMode, m.MacTarget.MACAddress)

				m.PopupState = 4
				m.Overlay = updateOverlayModel(m, &m.MacForm)
				return m, nil
			}
		}
	}

	// The alert model is fed at the top of Update, so there is nothing to do
	// here but fall through.
	return m, cmd
}

func (m NetpalaData) View() string {
	// The VPN, Security and Device panes render one row per entry regardless
	// of the height they are given, so the layout budgets on their real sizes
	// and hands whatever is left to the two network lists.
	layout := computeLayout(
		common.WindowDimensions().Height,
		len(m.KnownNetworks), len(m.ScannedNetworks),
		len(m.VpnData), len(m.SecurityData), len(m.DeviceData),
	)

	m.Tables.SelectedBox = m.selectedBox
	m.StatusBar.Pane = m.selectedBox
	m.Tables.SelectedEntry = m.SelectedEntry
	m.Tables.KnownHeight = layout.Known
	m.Tables.ScannedHeight = layout.Scanned
	m.Tables.VPNHeight = len(m.VpnData)
	m.Tables.SecurityHeight = len(m.SecurityData)
	m.Tables.DeviceHeight = len(m.DeviceData)

	m.Tables.DeviceData = m.DeviceData
	m.Tables.VpnData = m.VpnData
	m.Tables.SecurityData = m.SecurityData
	m.Tables.KnownNetworks = m.KnownNetworks
	m.Tables.ScannedNetworks = m.ScannedNetworks
	m.Tables.Colors = m.Colors

	switch m.PopupState {
	case 0:
		m.Overlay = updateOverlayModel(m, &m.Form)
		return m.Alert.Render(m.Overlay.View() + m.StatusBar.View())
	case 1:
		m.Overlay = updateOverlayModel(m, &m.Confirmation)
		return m.Alert.Render(m.Overlay.View() + m.StatusBar.View())
	case 2:
		m.Overlay = updateOverlayModel(m, &m.PasswordForm)
		return m.Alert.Render(m.Overlay.View() + m.StatusBar.View())
	case 3:
		m.Overlay = updateOverlayModel(m, &m.DnsForm)
		return m.Alert.Render(m.Overlay.View() + m.StatusBar.View())
	case 4:
		m.Overlay = updateOverlayModel(m, &m.MacForm)
		return m.Alert.Render(m.Overlay.View() + m.StatusBar.View())
	case 5:
		m.Overlay = updateOverlayModel(m, &m.VpnForm)
		return m.Alert.Render(m.Overlay.View() + m.StatusBar.View())
	case 6:
		m.Overlay = updateOverlayModel(m, &m.HelpForm)
		return m.Alert.Render(m.Overlay.View() + m.StatusBar.View())
	default:
		return m.Alert.Render(m.Tables.View() + m.StatusBar.View())
	}
}

func main() {
	m := NetpalaModel()
	p := tea.NewProgram(m, tea.WithAltScreen())

	// The agent has to be able to reach the TUI, and Send is the only way in
	// from a D-Bus goroutine. It cannot be handed over at construction because
	// the model is built before the program that runs it, so it is handed over
	// here, before anything is drawn.
	//
	// Unregistering on the way out matters more than it looks: NetworkManager
	// keeps asking a registered agent, and one belonging to a process that has
	// gone leaves every secret request waiting for a timeout.
	m.Agent.SetPrompt(p.Send)
	defer m.Agent.Unregister()

	// Say why the window went away. Bubbletea turns a panic in a command
	// goroutine into a cancelled program, so dropping this error meant netpala
	// closed mid-session with nothing on the terminal to explain it.
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "netpala exited:", err)
		m.Agent.Unregister()
		os.Exit(1)
	}
}

func updateOverlayModel(m NetpalaData, popup tea.Model) overlay.Model {
	newOverlay := overlay.Model{
		Background: &m.Tables,
		Foreground: popup,
		XPosition:  overlay.Left,
		YPosition:  overlay.Center,
		XOffset:    common.CalculatePadding(popup.View()),
		YOffset:    0,
	}

	newOverlay.Update(tea.WindowSizeMsg{Width: m.Width, Height: m.Height})
	return newOverlay
}

// handleDataMsg applies the messages that describe system state rather than
// user input: device, network, VPN, security and DNS refreshes, plus the
// timers that drive them and any error worth surfacing.
//
// These must land whether or not a popup is open, so Update dispatches them
// before the popup switch. handled is false for anything else, leaving key
// presses and window resizes to the popup and the main switch.
//
// Every one of these messages can shorten a pane under the cursor, so the
// clamp is applied here rather than inside the individual cases. Written out
// per case it was missed twice -- the scan results and the device list both
// replaced their slice and left the cursor wherever it had been, which is an
// index out of range the next time a key reaches for the row under it. The
// body below returns on a dozen paths and the clamp has to apply to all of
// them, so it is a wrapper around applyDataMsg rather than a line in each.
func (m NetpalaData) handleDataMsg(msg tea.Msg) (NetpalaData, tea.Cmd, bool) {
	next, cmd, handled := m.applyDataMsg(msg)
	if handled {
		next.clampSelection()
	}
	return next, cmd, handled
}

func (m NetpalaData) applyDataMsg(msg tea.Msg) (NetpalaData, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case common.DeviceUpdateMsg:
		m.DeviceData = msg
		return m, nil, true

	case common.EapProfileMsg:
		// The answer to the read that pressing edit started. Dispatched here
		// rather than in a popup state because when it was asked for there was
		// no popup, and this is what opens one.
		if m.EditTarget.Path == "" || msg.Path != m.EditTarget.Path {
			// The target was cleared or changed while the bus was answering,
			// so this is the answer to a question nobody is waiting for.
			return m, nil, true
		}
		if m.PopupState != -1 {
			// Something else got there first. Dropping the read is better than
			// taking the screen off whatever is now in front of it.
			m.EditTarget = common.KnownNetwork{}
			return m, nil, true
		}
		var formCmd tea.Cmd
		m.Form, formCmd = m.freshEapForm()
		m.Form.LoadProfile(m.EditTarget, msg)
		m.PopupState = 0
		m.Overlay = updateOverlayModel(m, &m.Form)
		return m, formCmd, true

	case common.SecretRequestMsg:
		// NetworkManager asking, rather than anything the user pressed, so this
		// is dispatched here for the same reason EapProfileMsg is: when the
		// question was asked there was no popup, and this is what opens one.
		if m.PopupState != -1 {
			// Something else is in front of the screen. Taking it away to ask
			// about an activation the user may know nothing about is worse than
			// declining, and declining is an answer -- the call is released
			// rather than left to time out.
			m.Agent.Cancel(msg.ID)
			return m, nil, true
		}
		m.PasswordForm = models.ModelPasswordInput(m.Colors)
		m.PasswordForm.RequestID = msg.ID
		m.PasswordForm.SSID = msg.SSID
		m.PasswordForm.Message = common.SecretRequestPrompt(msg.Retrying)
		m.PasswordForm.Password.Focus()
		m.PopupState = 2
		m.Overlay = updateOverlayModel(m, &m.PasswordForm)
		return m, nil, true

	case common.SecretRequestTimedOutMsg:
		// The agent stopped waiting. Leaving the popup up would invite an
		// answer that has nowhere to go.
		if m.PopupState != 2 || m.PasswordForm.RequestID != msg.ID {
			return m, nil, true
		}
		m.PopupState = -1
		m.PasswordForm = models.ModelPasswordInput(m.Colors)
		return m, m.Alert.NewAlertCmd(bubbleup.WarnKey,
			"Password request timed out and was declined."), true

	case common.ScanningStateMsg:
		// The flag, on the device that reported it, in place: reading the list
		// back from NetworkManager is the thing this message exists to avoid.
		// Mutating the slice is safe because the model it came from is on its
		// way out -- Update is handed a copy and the previous one is dropped.
		for i := range m.DeviceData {
			if m.DeviceData[i].Path == msg.DevicePath {
				m.DeviceData[i].Scanning = msg.Scanning
				break
			}
		}
		return m, nil, true

	case common.VpnUpdateMsg:
		m.VpnProfiles = msg
		m.rebuildVpnData()
		return m, nil, true

	case common.VpnProvidersUpdateMsg:
		m.VpnProviders = msg
		m.rebuildVpnData()
		return m, nil, true

	case common.RefreshVpnProvidersMsg:
		return m, m.refreshVpnProvidersCmd(), true

	// The tick belongs with the data messages, not in the main switch. Every
	// popup forwards what it does not recognise to its own model and returns,
	// so a tick that arrived while one was open never reached the handler --
	// and the handler is the only thing that re-arms the timer. tea.Tick fires
	// once, so the periodic refresh stopped for the rest of the session the
	// first time a prompt happened to be up when it landed. Connecting to a
	// network puts the password prompt on screen, which is exactly when it
	// was most likely to be lost.
	case common.PeriodicRefreshMsg:
		return m, tea.Batch(
			dbus.RefreshAllData(m.Conn),
			// Re-read unit state so a systemctl change made elsewhere shows up.
			func() tea.Msg {
				return common.SecurityUpdateMsg(
					network.GetSecurityServices(m.Conn, m.Config.Security.Services))
			},
			// Vendor daemons are read from systemd and the kernel rather than
			// from NetworkManager, so no D-Bus signal announces their changes.
			// The tick is the only thing that notices.
			m.refreshVpnProvidersCmd(),
			func() tea.Msg {
				return common.DnsStateMsg{
					Effective: common.SystemResolvers(),
					Applied:   network.AppliedResolvers(m.Conn),
				}
			},
			dbus.RefreshTicker(),
		), true

	case common.SecurityUpdateMsg:
		m.SecurityData = msg
		return m, nil, true

	case common.DnsStateMsg:
		m.EffectiveDNS = msg.Effective
		m.AppliedDNS = msg.Applied
		return m, nil, true

	case common.KnownNetworksUpdateMsg:
		// Assigned before the filter runs, not after: the filter takes the
		// saved SSIDs out of the scan list, so running it against the list
		// being replaced left a network that had just been saved sitting in
		// New Networks until the next scan came in.
		m.KnownNetworks = msg
		m.FilterKnownFromScanned()

		// No listener here: WaitForDBusSignal re-arms itself, and arming one
		// from this handler too is what used to double the reader count.
		return m, m.onConnectionChanged(), true

	case common.ScannedNetworksUpdateMsg:
		// The `nil` message is the trigger from the listener. Access points
		// come and go constantly, so the scan itself waits for the churn to
		// settle rather than running once per signal.
		if msg == nil {
			return m, tea.Tick(500*time.Millisecond, func(t time.Time) tea.Msg {
				return common.PerformScanRefreshMsg{}
			}), true
		}
		// This is the actual data from a completed scan. The cursor is held on
		// the network it was on rather than on the row number: a scan that
		// drops an access point above it shifts everything up, and the row the
		// cursor keeps is then a different network to the one that was there
		// when Enter was reached for.
		under := m.scannedUnderCursor()
		m.ScannedNetworks = msg
		m.FilterKnownFromScanned()
		m.keepCursorOn(under)
		return m, nil, true

	case common.PerformScanRefreshMsg:
		// The debounce timer fired, now perform the scan.
		return m, dbus.GetScanResults(m.Conn), true

	case common.DeviceFailedMsg:
		// Named from the list rather than read back off the bus: the device is
		// already in DeviceData, and a second round trip to fetch a string
		// netpala is holding would also race the radio being switched off.
		//
		// A device that is not in the list is not reported at all. Every device
		// on the machine emits StateChanged, and this one runs a p2p device and
		// an ethernet port alongside the radio; alerting about a failure on
		// hardware netpala does not show would be noise the user cannot act on.
		iface := m.deviceIface(msg.DevicePath)
		if iface == "" {
			return m, nil, true
		}
		return m, m.Alert.NewAlertCmd(bubbleup.WarnKey,
			common.DeviceFailedText(iface, msg.Reason)), true

	case common.DeviceResetMsg:
		// Not an ErrMsg and not silent: the reset worked, and a reset that
		// worked is indistinguishable from a keypress that did nothing.
		return m, m.Alert.NewAlertCmd(bubbleup.InfoKey, dbus.ResetText(msg)), true

	case common.MacRevertedMsg:
		// Not an ErrMsg: nothing the user did was wrong, and the situation has
		// already been repaired. They still have to be told, because the
		// setting they chose is not the one now in effect.
		return m, m.Alert.NewAlertCmd(bubbleup.WarnKey, dbus.MacRevertedText(msg)), true

	case common.ErrMsg:
		// 1. Generate the command. This command produces the internal 'alertMsg'
		//    that the AlertModel is waiting for.
		alertCmd := m.Alert.NewAlertCmd(bubbleup.ErrorKey, "Error: "+msg.Err.Error())

		// 2. Update the main model's error state.
		m.Err = msg.Err

		// 3. Return the command.
		// NOTE: Do NOT call m.Alert.Update(msg) here.
		return m, alertCmd, true

	case common.RefreshKnownNetworksMsg:
		return m, func() tea.Msg {
			return common.KnownNetworksUpdateMsg(network.GetKnownNetworks(m.Conn))
		}, true

	}
	return m, nil, false
}
