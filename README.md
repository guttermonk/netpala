
<div align="center">
  <h2> Netpala (Impala Go Edition) </h2>
</div>


A lightweight (hopefully) terminal-friendly NetworkManager wrapper written in Go.
It’s a clone of Impala, whose interface was good enough to be worth having in Go.

---

## 📸 Demo

![Netpala](./netpala.png "Netpala")

---

## 💡 Prerequisites

A Linux-based OS with NetworkManager and dbus running.
**Compatible with both wpa_supplicant and iwd backends.**

---

## 🚀 Installation

### Binary Release

Pre-built binaries coming soon.

---

### Install from AUR

> **This fork is not packaged in the AUR.** The `netpala` AUR package tracks
> [joel-sgc/netpala](https://github.com/joel-sgc/netpala), the upstream project
> this was forked from, and does not include the changes here. Install from
> source or with Nix instead.

---

### Install from Source (Go)

```bash
git clone https://github.com/guttermonk/netpala.git
cd netpala
go build
./netpala
```

You'll need:

- Go 1.25.4+
- NetworkManager running
- dbus available

---

### Install with Nix

#### Run directly without installing

```bash
nix run github:guttermonk/netpala
```

#### Install to profile

```bash
nix profile install github:guttermonk/netpala
```

#### Add to NixOS configuration

**1. Add the flake as an input.** In your `flake.nix`:

```nix
{
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    netpala.url = "github:guttermonk/netpala";
    # Optional: build netpala against your own nixpkgs rather than its pinned one
    netpala.inputs.nixpkgs.follows = "nixpkgs";
  };

  outputs = { nixpkgs, netpala, ... }@inputs: {
    nixosConfigurations.myhost = nixpkgs.lib.nixosSystem {
      system = "x86_64-linux";
      # Pass inputs through so configuration.nix can reach them
      specialArgs = { inherit inputs; };
      modules = [ ./configuration.nix ];
    };
  };
}
```

**2. Import the module in `configuration.nix`:**

```nix
{ inputs, ... }:
{
  imports = [ inputs.netpala.nixosModules.default ];

  programs.netpala.enable = true;
}
```

That installs netpala system-wide and ensures dbus is enabled. The module also
takes `programs.netpala.package` if you want to override the build.

If you would rather not use the module, add the package directly — you are then
responsible for NetworkManager and dbus yourself:

```nix
{ inputs, pkgs, ... }:
{
  environment.systemPackages = [ inputs.netpala.packages.${pkgs.system}.default ];
}
```

**3. Rebuild:**

```bash
sudo nixos-rebuild switch --flake .#myhost
```

#### Optional: transparent Tor proxying

The Security pane can toggle a transparent Tor proxy, but netpala does not ship
the firewall rules — they live in
[`contrib/tor-transparent/`](contrib/tor-transparent/) so you can review them
before trusting them. Copy that directory next to your `configuration.nix` and:

```nix
{
  imports = [ ./tor-transparent/tor-transparent.nix ];

  services.torTransparent = {
    enable = true;
    # Units netpala may start and stop without a password prompt. Keep in step
    # with the [[security.services]] entries in your netpala config.toml.
    allowedUnits = [
      "tor-transparent.service"
      "dnscrypt-proxy2.service"
      "i2pd.service"
    ];
  };
}
```

Enabling the module installs the rules **dormant** — it does not route anything
through Tor until the unit is started, from the Security pane or with
`systemctl start tor-transparent`. See that directory's files for what the
ruleset does and its limitations.

#### Optional: I2P

I2P needs nothing netpala-specific — the Security pane is a generic systemd
toggle and `i2pd.service` is in the default service list:

```nix
services.i2pd = {
  enable = true;
  # How applications reach I2P. Off by default, so without it the daemon
  # runs and nothing can use it.
  proto.sam.enable = true;
  # Web console on http://127.0.0.1:7070. Joining I2P takes minutes, and this
  # is the only way to see whether tunnels are built rather than inferring it
  # from an application that is silently getting nowhere.
  proto.http.enable = true;
};
services.torTransparent.directUsers = [ "i2pd" ];
```

**Tor, DNSCrypt and I2P can all run at once**, which is what that second line
is for. They are not alternatives: each owns a different class of traffic —
DNSCrypt answers DNS, Tor carries clearnet and `.onion`, and I2P carries
`.i2p`, an address space Tor cannot reach at all.

For that to work, i2pd's own traffic has to reach I2P peers **directly**.
Without the exemption the ruleset drops it: I2P's main transport is UDP, which
is dropped as unroutable through Tor, and its TCP would be redirected into
Tor's TransPort, where exits refuse the ports I2P peers use. Tunnelling I2P
through Tor is not the alternative — it breaks I2P's transport and buys
nothing, since I2P is itself an anonymity network.

`directUsers` is empty by default because it is a deliberate hole in a
fail-closed ruleset, and enabling the module should not quietly open one. With
i2pd listed, its traffic leaves directly: still I2P-encrypted and only to I2P
peers, so nothing is in plaintext, but **identifiable as I2P on the wire**. If
your threat model includes hiding that you use an anonymity network at all,
that matters; if it is anonymising what you do, I2P provides that itself.

Note that I2P is an overlay for I2P-internal services rather than a
general-purpose exit, so there is no transparent-proxy equivalent to the Tor
setup. Applications opt in: a browser through the HTTP proxy on
`127.0.0.1:4444` or SOCKS on `4447`, and anything needing its own tunnels —
a BitTorrent client, say — through SAM on `7656`.

Two things to expect. **Addresses have to be inside I2P**: a `.i2p` site, or a
torrent whose swarm and tracker are on the network. A clearnet address will not
resolve over I2P however the client is configured, because there is nothing
there to reach. And it is **slow** — a high-latency overlay by design, fine for
long-running transfers and frustrating if you expect clearnet speeds.

If you have listed `i2pd.service` in `managedUnits`, remember it no longer
starts at boot: turn it on in the Security pane and give it a few minutes to
build tunnels before expecting anything to work.

#### Development shell

```bash
git clone https://github.com/guttermonk/netpala.git
cd netpala
nix develop
```

---

### Omarchy / Waybar launcher example

```bash
#!/bin/bash
$TERMINAL --title=com.omarchy.netpala netpala
```

## Hyprland floating window rules
```bash
windowrule = float 1, match:title com.omarchy.netpala
```

---

## 🪄 Usage

### Global

- Tab / Shift+Tab : Switch between sections
- j / Down : Scroll down
- k / Up : Scroll up
- s : Force scan
- i : Import a WireGuard config
- ? : Show all keys for the current section
- q / Ctrl+C: Quit

> `i` works from any pane, not just the VPN one — it has to, since the VPN pane
> hides itself until there is a profile in it, which is exactly where you are
> when importing your first tunnel.

### Networks

- Space / Enter : Connect / Disconnect
- Delete / Backspace : Remove network
- e : Edit the saved credentials
- a : Toggle auto-connect
- h : Toggle hidden
- d : Switch DNS provider
- m : Switch MAC address mode

### VPN

- Space / Enter : Connect / Disconnect
- Delete / Backspace : Delete the saved profile
- a : Toggle auto-connect
- d : Switch the tunnel's DNS provider

### Device

- Space / Enter : Switch the radio on or off
- r : Reset the device

#### Why a connection failed

A failed activation used to leave `failed` in the State column and nothing
else. That one word covers a wrong password, an access point that has gone
away, a DHCP server that never answered and a supplicant that hung — four
situations calling for four different responses, and telling them apart meant
`journalctl -u NetworkManager`.

NetworkManager carries the reason on the signal that announces the failure, so
netpala now reads it out and shows it:

```
   wlp192s0: connection failed - supplicant timed out associating
```

One of these is worth spelling out. `no secrets - nothing answered the password
request` does **not** mean the saved password is wrong. After an association
timeout NetworkManager asks for a *new* secret, which deliberately bypasses the
stored one and needs a registered secret agent to answer. A profile holding a
perfectly good key reports this, so the message names the mechanism rather than
blaming the key. See [the secret agent](#the-secret-agent) below, which is what
stops that request dead-ending.

#### Resetting the device

`r` puts a wireless device back into a state it can connect from. It is the
deliberate version of what people do by hand when a radio will not come back:
toggling it off and on, or clicking through `nmtui` until something moves.

Both of those work by accident when they work at all. A radio toggle re-runs
the same autoconnect decision and lands on the same access point, which is why
an adapter stuck against one bad AP stays stuck however many times you toggle
it. So `r` picks its route from how far down the device actually is:

- **unavailable** — the radio is off, rfkilled, or the driver has gone away.
  There is no activation to drop and nothing to scan with, so the radio is
  cycled off and back on. A device coming back from nothing is not an explicit
  disconnect, so NetworkManager runs autoconnect for it unprompted.
- **anything else** — the activation is dropped, the device's autoconnect is
  put back, a fresh scan is requested, and the profile is brought back up.

Those last two steps are both load-bearing, and the reason why is worth writing
down because the obvious assumption is wrong.

`Disconnect` does not only disconnect: NetworkManager reads it as *and stop
bringing things up on this device by yourself*, and clears the device's
`Autoconnect` property to make it stick. Left alone, the radio would sit there
for the rest of the session never reconnecting on its own — the key meant to
fix the connection would be the thing that broke it.

But putting that property back is **not** what gets the connection back.
Measured against NetworkManager 1.56: after a `Disconnect` and a restore, the
device sits in `DISCONNECTED` with `Autoconnect` true and stays there
indefinitely. The property is a permission, not a trigger, and the explicit
disconnect also leaves the profile blocked for autoconnect on its own account.
So netpala asks explicitly, reactivating the profile the device was on — the
live one if there is one, otherwise the most recently used profile available on
that device, skipping any the user has switched autoconnect off for.

If there is no saved network to go back to, the alert says so rather than
leaving you waiting for a reconnect that is not coming.

`r` only works on the Device pane. It acts on hardware rather than on the row
under the cursor, and a key that quietly kicked the adapter while the cursor
was on a saved profile would be worse than one that is not there.

---

## The secret agent

netpala registers itself with NetworkManager as a secret agent while it runs,
and unregisters on the way out.

This closes the hole that made a failed association unrecoverable from inside
netpala. When NetworkManager decides it needs a password it does not have, it
asks the registered agents. With none listening, the activation fails outright:

```
device (wlp192s0): no secrets: No agents were available for this request.
device (wlp192s0): Activation: failed for connection 'nikolatesla2'
```

and the profile is left blocked for autoconnect. Toggling the radio does not
clear that. The only way back used to be another program that *does* register
an agent — `nmtui`, `nm-applet` — whose presence fixed it as a side effect of
existing, which is exactly as reliable as it sounds.

So a request that needs a person now puts a prompt on screen instead of
dead-ending. What the agent does with a request depends on the flags:

- **NetworkManager sent the secret along** — handed straight back, no prompt.
  This case should be invisible.
- **A password is needed and NetworkManager permits asking** — the password
  popup opens, naming the network, and the answer goes back to the call
  NetworkManager is still holding open.
- **A password is needed and asking is not permitted** — declined. Declining is
  an answer: NetworkManager moves on and fails the activation cleanly rather
  than waiting out a timeout.

Everything the agent cannot answer is declined the same way. It has one password
field, so it answers requests for one password — a WPA pre-shared key or an EAP
password. A WEP key, a VPN's secrets, a modem PIN, or a request naming several
secrets at once are all refused rather than half-answered, since a partial reply
just leaves NetworkManager asking again for the rest.

### What the prompt does not do

**It cannot pre-fill the saved key.** NetworkManager strips the secrets an agent
is not entitled to before passing the connection on — a request for
`802-11-wireless-security` arrives carrying `key-mgmt` and `psk-flags` and no
`psk`. Reading it back off the profile instead is the obvious move and it
*deadlocks*: `Settings.Connection.GetSecrets` is a call into NetworkManager,
made from inside a call NetworkManager is waiting on, for the same secret. Both
sides then wait for the other. So the prompt asks rather than offering a retry.

**It does not claim your password is wrong.** On a retry the popup says:

```
NetworkManager refused the saved key.
It may still be right - an association
that times out looks the same.
```

which is the honest position, because NetworkManager cannot tell the two apart
either. A Wi-Fi 7 access point whose 2.4 GHz link associates but never finishes
the 4-way handshake produces exactly the same request as a mistyped key.

### Things worth knowing

An agent serves the whole session, not just netpala. While netpala is running it
may be asked for a secret by an activation something else started, so a prompt
can appear without you having pressed anything — that is the feature working,
not a bug. If another agent is also registered, NetworkManager asks them in
turn; having both is normal and supported.

If registration fails, netpala says so once and carries on without it. It ran
that way for its whole life until now; losing the agent costs the recovery path,
not the program.

---

### The status bar and the help popup

The layout budgets **exactly one row** for the status bar — a bar that wrapped
would push the bottom of the device table off the screen. Known Networks had
twelve keys to advertise and room for about nine, so the hints at the end were
silently dropped, pane navigation among them.

So the bar carries only what you need to find your way around and act on a row:

```
   k/↑ Up | j/↓ Down | ⤶/␣ Dis/Connect | ⇥ Next | ⇤ Prev | ? Help | q/^C Quit
```

Everything else is in `?`, listed for the section the cursor is in:

```
┌──────────────────────────────────────────────────────────────┐
│                             Keys                             │
│                                                              │
│   Known Networks                                             │
│     ⤶/␣         Dis/Connect                                  │
│     ⌫/⌦         Remove                                       │
│     e           Edit                                         │
│     a           Auto                                         │
│     h           Hidden                                       │
│     d           DNS                                          │
│     m           MAC                                          │
│                                                              │
│   Anywhere                                                   │
│     s           Scan                                         │
│     i           Import                                       │
│                                                              │
│   Getting around                                             │
│     k/↑         Up                                           │
│     j/↓         Down                                         │
│     ⇥           Next                                         │
│     ⇤           Prev                                         │
│     q/^C        Quit                                         │
│                                                              │
│                           ⎋ close                            │
└──────────────────────────────────────────────────────────────┘
```

Grouped by what the keys act on, and **pane-specific**: the VPN section shows
no Hidden or MAC, and Security shows only its toggle, because a key that does
nothing here is worse than one that is not mentioned. `⎋`, `q`, `⤶` or `?`
again closes it.

> **`?`, not `h`** — `h` is already Toggle Hidden. `?` is also what `less`,
> `vim` and most TUIs use. If you would rather have `h`, move `toggle_hidden`
> to another key first:
>
> ```toml
> [keybindings.toggle_hidden]
> keys = ["H"]
>
> [keybindings.help]
> keys = ["h"]
> ```

### Pane layout

The panes read **Known Networks, VPN, New Networks, Security, Device**. The two
lists of saved profiles — the things you connect to — sit together at the top,
and VPN's columns are laid out against the grid immediately above them. New
Networks is for discovery and follows.

Name takes the first third of the Known Networks pane and the six detail
columns divide the remaining two thirds evenly. The VPN pane sits on the same
grid with four columns instead of six — Type over Security, Endpoint over MAC,
DNS over Auto, Auto over Signal. New Networks and Security are three equal
thirds. The `>` marker sits *inside* the first third rather than beside it, so
the first column boundary lands on the same fraction in every pane and the
whole view lines up when read top to bottom.

**Every pane reserves the marker column, including the ones with nothing to
mark.** A scan result is not connected to anything, so New Networks never shows
a `>` — but it keeps the five columns anyway, because without them its Name
would start hard against the left border, five columns adrift of every other
pane:

```
┌ Known Networks ──────────────────────────────────────────────────────────────┐
│             Name         Security    DNS      MAC    Hidden    Auto   Signal │
│  >        home-wifi      wpa2-psk DNSCrypt  Stable    false    true    92%   │
└──────────────────────────────────────────────────────────────────────────────┘
┌ Virtual Private Networks ────────────────────────────────────────────────────┐
│             Name           Type            Endpoint            DNS     Auto  │
│  >       mullvad-se      WireGuard   185.65.135.170:51820     Custom   true  │
└──────────────────────────────────────────────────────────────────────────────┘
┌ New Networks ────────────────────────────────────────────────────────────────┐
│             Name                  Security                   Signal          │
│          cafe-guest               wpa2-psk                    65%            │
└──────────────────────────────────────────────────────────────────────────────┘
┌ Security ────────────────────────────────────────────────────────────────────┐
│            Service                  Unit                     State           │
│  >        DNSCrypt        dnscrypt-proxy2.service           running          │
└──────────────────────────────────────────────────────────────────────────────┘
```

```
┌ Known Networks ──────────────────────────────────────────────────────────────┐
│             Name         Security    DNS      MAC    Hidden    Auto   Signal │
│                                                                              │
│  >        home-wifi      wpa2-psk DNSCrypt  Stable    false    true    92%   │
└──────────────────────────────────────────────────────────────────────────────┘
```

An even split means every detail column is as narrow as six columns of that
space allows, so **below 85 columns the DNS cell truncates** — `Cloudflare`
shows as `Cloudf...`. That is the cost of the even split rather than a bug; at
85 columns and up everything fits. Cells truncate and never wrap, because the
layout budgets exactly one row per network.

The auto-connect column is headed `Auto` on a narrow terminal and
`Auto-Connect` from 108 columns up, where its column can hold the full word.
Headers are shortened rather than left to overflow for the same reason: lipgloss
*wraps* a header that does not fit, and a second header row would push the
bottom of the view off the screen.

### VPN Pane

Lists the saved NetworkManager profiles whose type is `vpn` or `wireguard`, and
hides itself when there are none.

```
┌ Known Networks ──────────────────────────────────────────────────────────────┐
│             Name         Security    DNS      MAC    Hidden    Auto   Signal │
│                                                                              │
│  >        home-wifi      wpa2-psk DNSCrypt  Stable    false    true    92%   │
└──────────────────────────────────────────────────────────────────────────────┘
┌ Virtual Private Networks ────────────────────────────────────────────────────┐
│             Name           Type            Endpoint            DNS     Auto  │
│                                                                              │
│  >       mullvad-se      WireGuard   185.65.135.170:51820     Custom   true  │
└──────────────────────────────────────────────────────────────────────────────┘
```

The VPN pane sits directly under Known Networks and on the same grid, so the
headings read down the screen: **Type under Security, Endpoint under MAC, DNS
under Auto, Auto under Signal.**

What is placed is the heading text, not the column edge — a header is centred in
its column, so a column spanning two of the grid's slots puts its label on the
seam between them rather than over either. Endpoint therefore spans *three*
slots (DNS, MAC, Hidden) so that its label lands on the middle one, which is
also why it has the most room: endpoints are long.

The cost is the Type column, which is one slot wide. **Below 93 columns a long
plugin name truncates** — `OPENCONNECT` shows as `OPENCO...`. Giving Type two
slots would fit it, at the price of its heading sitting between Security and
DNS instead of over Security.

**Connecting a VPN does not drop your Wi-Fi** — the tunnel rides on top of it,
so the Known Networks row keeps its `>` marker and both show as connected. A
`vpn`-type profile is layered by NetworkManager over the active connection; a
`wireguard` profile gets its own device. Either way, if the Wi-Fi goes, the
tunnel goes with it.

#### Which connection your traffic actually uses

Two rows marked connected, and `>` alone cannot say which one traffic leaves
by — so the pane titles say it instead:

```
┌ Known Networks - carrying mullvad-se ────────────────────────────────────────┐
```

```
┌ Virtual Private Networks - connected, but not carrying your traffic ─────────┐
```

The first means the Wi-Fi is the carrier and the tunnel is the way out. The
second is the case worth catching: **the tunnel is up and your traffic is still
going around it.** A split-tunnel profile — one whose `AllowedIPs` is a subnet
rather than `0.0.0.0/0` — looks exactly like a working full tunnel in the pane,
and "connected" is true for both.

This is NetworkManager's own answer, not a guess: `PrimaryConnection` is
defined as the holder of the default route, and names the VPN rather than the
device underneath it when a VPN has taken that route.

The Endpoint column is the far end of the tunnel, which is not something the
profile name can be trusted to tell you. WireGuard keeps it per peer, so a
config with several peers shows the first and a count of the rest
(`10.0.0.1:51820 +2`); VPN plugins bury it in a plugin-specific field, and one
netpala does not recognise shows a blank rather than a guess.

#### The tunnel's DNS

`d` opens the same picker the Known Networks pane uses, pointed at the VPN
profile. A tunnel carries its own resolvers — a provider's config almost always
sets them — and **while the tunnel is up those are what the machine resolves
through**, not the ones on the network underneath. So they need to be reachable
and visible from the row that owns them.

Two differences from the wireless picker:

- The empty option is **None**, not DHCP. Nothing hands out resolvers inside a
  tunnel; the row means "this profile pins none of its own", and the machine
  goes on using whatever the underlying network supplies.
- Applying to a **live** tunnel takes it down and brings it back up, because
  NetworkManager reads the profile when the tunnel comes up. Nothing else
  rewrites `resolv.conf` for an already-running tunnel. Your Wi-Fi is not
  touched.

Choosing DNSCrypt starts the local proxy the same way it does for a network —
the proxy has to be listening whoever is going to send it queries.

Auto-connect writes `connection.autoconnect` on the profile. For a `wireguard`
profile this behaves like any other device connection. For a `vpn` plugin
profile, whether NetworkManager brings it up unprompted has varied by version —
the dependable way to chain one to a network is `connection.secondaries` on
that network's profile. netpala writes the setting and reports it back either
way.

Deleting always asks first. It is not a toggle, and for a WireGuard profile the
private key is stored in the profile and goes with it.

#### Importing a WireGuard config

`i` takes a `wg-quick` config — the `.conf` every provider hands out — and saves
it as a NetworkManager profile. The profile is named after the file, the way
`wg-quick` derives an interface from it: `mullvad-se.conf` becomes the
`mullvad-se` tunnel.

Type the path, or browse for it:

```
┌──────────────────────────────────────────────────────────────┐
│                  Import a WireGuard config                   │
│                                                              │
│ ┌──────────────────────────────────────────────────────────┐ │
│ │ ~/mullvad-se.conf                                        │ │
│ └──────────────────────────────────────────────────────────┘ │
│                                                              │
│           ┌────────────────┐    ┏━━━━━━━━━━━━━━━━┓           │
│           │     Browse     │    ┃      Open      ┃           │
│           └────────────────┘    ┗━━━━━━━━━━━━━━━━┛           │
│                                                              │
│                 ⇥ move · ⤶ choose · ⎋ cancel                 │
└──────────────────────────────────────────────────────────────┘
```

Tab moves between the field and the two buttons; **the focused one has a heavy
border** as well as a different colour, so which key does what is visible
without relying on being able to tell two shades apart. The field holds focus
when the popup opens, so typing a path you already know still works
immediately.

**Browse** opens a file list. It starts beside whatever is already typed — so
correcting a nearly-right path does not send you back to the top — and
otherwise at your home directory, where a browser download lands. Only `.conf`
is selectable; anything else is listed but greyed out, so a file with an
unexpected name is still visible and can be typed in by hand. `⌫` and `←` go up
a directory, `⎋` goes back to typing.

Either way it reads the file and shows what is in it before writing anything:

```
┌──────────────────────────────────────────────────────────────┐
│                      Import mullvad-se?                      │
│                                                              │
│   Interface   mullvad-se                                     │
│   Endpoint    185.65.135.170:51820                           │
│   Routes      all traffic from this machine                  │
│   DNS         10.64.0.1                                      │
│                                                              │
│ The private key is stored in the profile, readable by root.  │
│ NetworkManager cannot carry over: postup = ..., table = off  │
│ Imported switched off; connect it from the pane.             │
│                                                              │
│           ┏━━━━━━━━━━━━━━━━┓    ┌────────────────┐           │
│           ┃     Import     ┃    │     Cancel     │           │
│           ┗━━━━━━━━━━━━━━━━┛    └────────────────┘           │
│                                                              │
│           ⇥ move · ⤶ choose · ⎋ pick another file            │
└──────────────────────────────────────────────────────────────┘
```

Three things are worth knowing, and the summary says all of them:

- **What it routes.** A provider's config has `AllowedIPs = 0.0.0.0/0`, which
  means every packet. A mesh or split-tunnel config does not.
- **What was dropped.** `PostUp`, `PreUp`, `Table` and friends are `wg-quick`
  features implemented by shelling out, so NetworkManager has nothing to map
  them to. A `PostUp` is often a killswitch. Losing one silently would give you
  a tunnel that looks right and isn't, so they are named instead.
- **Where the key ends up.** In the profile, under
  `/etc/NetworkManager/system-connections/`, root-only. Adding it needs polkit
  `org.freedesktop.NetworkManager.settings.modify.system`.

**Importing does not connect.** Reading a file and sending all your traffic to a
provider are separate decisions, and the new row is one keypress from the
former. Auto-connect is off for the same reason.

A config that is incomplete or malformed is refused with a reason naming the
line, rather than being half-imported into a profile that fails later from
inside NetworkManager with a message about something else.

#### Vendor VPN daemons (Mullvad, Tailscale…)

Some providers do not ship a NetworkManager profile at all — they ship a daemon
and a CLI. They still belong in this pane, because "route my traffic through a
provider I have an account with" is one idea to a user however the software
happens to arrive.

```
┌ Virtual Private Networks ────────────────────────────────────────────────────┐
│             Name           Type            Endpoint            DNS     Auto  │
│                                                                              │
│  >       mullvad-se      WireGuard   185.65.135.170:51820     Custom   true  │
│  >         Mullvad        Daemon               -                -       -    │
└──────────────────────────────────────────────────────────────────────────────┘
```

The `-` cells are not empty, they are **unknown**. A daemon keeps its endpoint,
resolvers and reconnect setting inside its own configuration, where netpala
cannot read them — and `None` in the DNS column would be a lie, since a
provider almost always pins its own.

Select connects or disconnects. Delete, auto-connect and DNS say why they don't
apply rather than doing nothing: there is no NetworkManager profile behind the
row to change, and "deleting" Mullvad would mean uninstalling a package.

**This is the one place netpala runs an external command.** Everything else in
the program goes over D-Bus, which has a typed interface, a defined error and a
polkit policy behind it. Vendor daemons have no D-Bus API — starting
`mullvad-daemon` connects nothing, `mullvad connect` does — so the commands are
named in your config:

```toml
[[vpn.providers]]
name       = "Mullvad"
unit       = "mullvad-daemon.service"
interface  = "wg0-mullvad"
connect    = ["mullvad", "connect"]
disconnect = ["mullvad", "disconnect"]
```

Two things keep that exception contained. The commands are **argv arrays, never
shell strings** — nothing is word-split or interpolated, so a value containing
`;` or `$(...)` is an argument rather than a second command, because there is no
shell for it to reach. And they have a **30-second deadline**: `tailscale up` on
an unauthenticated node prints a URL and waits, and bubbletea has one update
goroutine with no way to cancel a command in flight, so without a deadline that
hangs the whole UI.

`interface` is how netpala tells *connected* from *the daemon is running*, which
are not the same thing and differ by the entire point of the feature. The row is
marked connected when that interface exists and is up. That is exact for a
provider which creates its device on connect and removes it on disconnect —
Mullvad does, which is why it is the only default. Tailscale keeps `tailscale0`
around whenever `tailscaled` runs, so it would read connected even after
`tailscale down`; add it yourself knowing that.

Connecting starts the unit first if it is not running, and waits for it to
become active before running the connect command — otherwise the CLI fails
against a socket that is not up yet and blames itself. Disconnecting only asks
the daemon to disconnect; stopping the unit is the Security pane's job.

One thing netpala deliberately will not tell you: **whether a daemon's tunnel is
carrying your traffic.** These providers route with a firewall mark and a policy
rule rather than through NetworkManager, so the answer that works for profiles
is not available. Rather than guess, the pane titles stay silent for daemon
rows — a warning saying "not carrying your traffic" over a tunnel carrying all
of it would be worse than none.

#### OpenVPN

There is no `.ovpn` importer. NetworkManager's lives in the
`NetworkManager-openvpn` plugin rather than in the D-Bus API, so netpala would
have to reimplement the plugin's option mapping to do it properly. Import with
nmcli and the profile appears in the pane like any other:

```bash
nmcli connection import type openvpn file work.ovpn
```

> **Neither the VPN pane nor the importer has been tried against a live
> tunnel.** Both are covered by unit tests and written against NetworkManager's
> documented settings, but no VPN profile has been on hand to test with. If
> something misbehaves, that is the first thing to suspect.

---

### DNS Provider Switcher

Pressing `d` on a known network opens a picker with four choices:

| Option | Servers |
| --- | --- |
| DHCP | none saved — uses whatever the router hands out |
| Cloudflare | `1.1.1.1`, `1.0.0.1` (+ IPv6) |
| Google | `8.8.8.8`, `8.8.4.4` (+ IPv6) |
| DNSCrypt | a local encrypted-DNS proxy, `127.0.0.1` by default |
| Custom | whatever you type, comma or space separated |

The setting is stored on the NetworkManager connection profile, so it is
per-network: your home Wi-Fi can keep the router's DNS while a coffee-shop
network is pinned to Cloudflare. Picking anything other than DHCP also sets
`ignore-auto-dns`, so the DHCP-supplied servers are not appended.

The current provider is shown in the DNS column of the Known Networks table.
If the connection being edited is the active one, netpala re-activates it so
the change applies immediately instead of at the next reconnect.

Picking anything other than DHCP also suppresses the router's IPv6 resolvers,
so a v4-only choice can't leak queries around your chosen provider.

#### DNSCrypt

**netpala does not run a DNSCrypt proxy and cannot speak the protocol.**
DNSCrypt is implemented by a separate daemon such as
[`dnscrypt-proxy`](https://github.com/DNSCrypt/dnscrypt-proxy), which listens on
loopback and encrypts queries upstream. This option just points the connection
profile at that daemon, so you need it installed and running first.

The proxy must listen on **port 53** — `/etc/resolv.conf` has no syntax for a
port, so a proxy on `127.0.0.1:5353` cannot be selected here. Configure the
address in `~/.config/netpala/config.toml`:

```toml
[dns]
dnscrypt_addresses = ["127.0.0.1"]
```

Because pointing at a proxy that isn't running takes out name resolution
entirely, netpala probes the listener when you highlight the row and shows
`(running)` or `(not responding)`. Applying a proxy that isn't answering takes
a second Enter to confirm. Any all-loopback DNS setting reads back as DNSCrypt,
so a non-default listener is still recognised.

---

### Editing a saved network

Pressing `e` on a known network changes the credentials it was saved with. It
is the one thing that previously needed the network to be deleted and joined
again -- which also threw away its DNS provider, its MAC mode and its
auto-connect setting, none of which had anything to do with a mistyped key.

What the popup asks for depends on what the network uses. A WPA2 or WPA3
personal network has one field:

```
┌──────────────────────────────────────────────────┐
│ mynetwork                                        │
│ ┌──────────────────────────────────────────────┐ │
│ │ ************                                 │ │
│ └──────────────────────────────────────────────┘ │
│ ^P show                                          │
│ blank leaves the current one                     │
│       ┌────────────┐      ┏━━━━━━━━━━━━┓         │
│       │   Cancel   │      ┃    Save    ┃         │
│       └────────────┘      ┗━━━━━━━━━━━━┛         │
└──────────────────────────────────────────────────┘
```

**A blank field means "leave it alone"**, which is why the popup says so. The
field cannot be pre-filled with the stored key -- NetworkManager hands secrets
only to a caller `polkit` allows -- so an empty box would otherwise read as
"this network has no password", and saving it would store an empty one.

An enterprise network opens the same form used to join one, on what the
profile actually holds: identity, password, CA certificate, EAP method and
phase 2. The two selectors start on the profile's own values rather than at the
top of their lists, so saving without touching them changes nothing. The
password behaves as above, blank included.

> **The other settings are keys, not fields.** Auto-connect, hidden, DNS and
> MAC are `a`, `h`, `d` and `m`, and they apply the moment you press them.
> They are deliberately not repeated here: two ways to set one thing is one
> too many, and a form that quietly rewrites a setting you came to this popup
> for an unrelated reason is worse than no form.

Saving writes the profile. If it is the network you are on, netpala
re-activates it so the new key is used now rather than at the next connect --
the same thing the DNS and MAC switchers do, and for the same reason:
NetworkManager keeps a running connection on the settings it started with.

An open or OWE network has no key to change and says so. WEP is refused, as it
is when joining one.

---

### MAC Address Switcher

Pressing `m` on a known network chooses what hardware address the interface
presents when it joins:

| Option | Behaviour |
| --- | --- |
| Default | whatever NetworkManager's global setting says |
| Stable | derived from the network — same every time you rejoin, different per network |
| Random | a fresh address on every connection |
| Permanent | the real hardware address |
| Explicit | an address you type |

**Stable is usually the right choice.** Your MAC is a permanent hardware
identifier broadcast to every access point you associate with, and no amount of
DNS encryption or onion routing hides it — a network you have joined before
recognises you, and networks can be correlated with each other. Stable breaks
that correlation while keeping the address consistent per network, so captive
portals and MAC allowlists carry on working. Random is stronger but re-triggers
portal logins; permanent is what you want only where a network identifies you
by address deliberately.

The mode is shown in the MAC column of the Known Networks table. Changing it
re-activates the connection, because the address is chosen when the interface
associates.

Explicit addresses are validated: a multicast address (odd first octet) is
rejected, since an interface claiming one would not receive its own traffic.

> **Your adapter has to support it.** Some drivers - Broadcom `wl` among
> them - advertise no MAC randomisation, and NetworkManager's attempts to set
> the address fail in the driver. Check with `iw list | grep -i randomis`
> before relying on Stable or Random; where it is unsupported, Permanent is
> the only mode that behaves.

> **Scanning is separate.** This setting covers association only. Wi-Fi
> scanning broadcasts an address too, controlled globally rather than per
> network — on NixOS, `networking.networkmanager.wifi.scanRandMacAddress = true`.

---

### Security Pane

An optional pane listing systemd units, toggled with the select key like a VPN.
It is aimed at things that change how traffic leaves the machine — a
transparent Tor proxy, a local DNSCrypt daemon.

```
┌ Security ────────────────────────────────────────────────────────────────────┐
│            Service                  Unit                     State           │
│                                                                              │
│              Tor          tor-transparent.service            active          │
│  >        DNSCrypt        dnscrypt-proxy2.service           running          │
└──────────────────────────────────────────────────────────────────────────────┘
```

The three columns are equal thirds of the pane, breaking on the same fractions
as the New Networks list above it so the two line up when read together. The
`>` marker sits *inside* the first third rather than beside it, which is what
keeps those boundaries in step.

**The pane hides itself when none of the configured units are installed**, so
it costs nothing if you don't use it. I2P is listed by default too:
`i2pd` needs no netpala-specific support - the pane is a generic systemd
toggle, so any unit works. Note that I2P is an overlay network for I2P-internal
services rather than a general-purpose exit, so there is no transparent-proxy
equivalent to the Tor setup. State is read from systemd on every
refresh rather than remembered, so a change made with `systemctl` shows up
correctly — netpala reports what is true, not what it last asked for.

Toggling needs a polkit rule permitting
`org.freedesktop.systemd1.manage-units` for each unit you want to control —
see `allowedUnits` in [`contrib/tor-transparent/`](contrib/tor-transparent/).
Without one you get an error naming the missing rule instead of a silent
failure.

#### Asking before starting a service

`confirm = "..."` puts the text in front of the user and waits for an answer
before the unit is started. Empty means start it straight away. **Only starting
is gated** — turning something off never asks, since a prompt between you and
switching a thing back off is exactly the wrong place for one.

```
┌────────────────────────────────────────────────────────────┐
│ Make this machine an I2P router?                           │
│                                                            │
│ Shared: your IP address, which every I2P peer you connect  │
│ to can see.                                                │
│                                                            │
│          ┏━━━━━━━━━━━━━━━━┓    ┌────────────────┐          │
│          ┃     Cancel     ┃    │    Confirm     │          │
│          ┗━━━━━━━━━━━━━━━━┛    └────────────────┘          │
│                                                            │
│              k/j choose · ⤶ accept · ⎋ cancel              │
└────────────────────────────────────────────────────────────┘
```

The prompt moves on **your configured Up/Down keys**, not just the arrows, and
the footer names whichever keys those are. The highlight starts on Cancel and
the focused button has a heavy border, so what Enter will do is legible without
depending on telling two colours apart. `⎋` always declines, whichever button
is highlighted.

It is free text in config rather than netpala recognising particular unit
names: what is worth consenting to depends on how the service is configured on
*your* machine, which netpala cannot infer.

Tor and I2P ship with one by default, because both change what leaves the
machine in ways you cannot see from the pane afterwards:

```toml
[[security.services]]
name    = "I2P"
unit    = "i2pd.service"
confirm = """
Make this machine an I2P router?

Shared: your IP address, which every I2P peer you connect to can see, and \
bandwidth and CPU spent relaying other users' traffic.

Not shared: any of your own data. What you relay is encrypted, you cannot \
read it, and it never leaves I2P for the clearnet. This is not an exit node.
"""
```

The default I2P text is worth reading once even if you never change it. I2P is
not Tor: every router relays, so enabling `i2pd` makes you a participant rather
than a client — `notransit = false` and `transittunnels = 2500` are stock
defaults. It is *not* an exit node, though; transit traffic never reaches the
clearnet, so the liability reasoning people carry over from Tor exits does not
apply.

The Tor text names what stops working, which is the part that bites: the
ruleset is fail-closed, so all UDP except DNS, all ICMP and IPv6 are dropped.
QUIC, VPNs, VoIP, games, NTP clock sync and local network discovery go with
them until it is switched off.

DNSCrypt deliberately ships without one — it is low-stakes, and the DNS picker
already guards the case that matters.

#### DNS and the local resolver are kept in step

`provides_dns = true` marks a unit that answers DNS on loopback. That unit and
the **DNSCrypt** option in the DNS picker are two halves of one thing, so
netpala keeps them consistent for the live connection:

| You do | netpala does |
| --- | --- |
| Switch the resolver **on** here | Asks whether the live connection should resolve through it |
| Pick DNSCrypt for the **active** network | Starts the resolver, then applies the DNS |
| Pick DNSCrypt for an **inactive** network | Saves the setting only — the resolver follows when that network is activated |
| Switch the resolver **off** here | Opens the DNS picker to choose a replacement first |

Ordering matters and is sequenced, never run in parallel: the resolver is
listening *before* `resolv.conf` points at it, and a replacement is applied
*before* the resolver goes away. That leaves no window where name resolution
is pointed at something that isn't there.

Switching the resolver on asks before moving DNS:

```
Resolve home-wifi through DNSCrypt?

DNSCrypt is starting either way. This is only about whether this
machine's DNS queries are sent to it.
```

**Declining still starts the unit** — it only leaves DNS where it is, which is
what you want if something else on the machine is the intended client. Earlier
versions did this without asking, on the reasoning that a resolver answering
nobody is pointless; but it rewrites the network profile and moves every lookup
on the machine, which is a good deal more than "start a service" implies.

The question is skipped when there is nothing to decide: no connection, or a
connection already pointed at the resolver. A unit that has **both**
`provides_dns` and a `confirm` text asks twice, because consenting to run
something and consenting to send it all your DNS are different questions and
folding the second into the first would hide it.

Switching the resolver off while the live connection uses it opens the picker
rather than warning you:

```
Switching DNSCrypt off - pick DNS for home-wifi first
```

Cancelling abandons the stop and leaves the resolver up. Choosing DNSCrypt in
that popup reads as "actually, keep it" and also abandons the stop. Saved
networks that aren't connected need no warning at all — their resolver is
started again when you connect to them.

#### Keeping a service off across reboots

By default the daemons run continuously and netpala toggles only the routing.
If you would rather netpala own whether they run at all — off at home for the
speed, on when travelling — list them as `managedUnits`:

```nix
services.torTransparent.managedUnits = [
  { unit = "tor-transparent.service"; }
  { unit = "dnscrypt-proxy.service"; }
  { unit = "i2pd.service"; }
];
```

Each listed unit is taken out of `multi-user.target`, so it no longer starts
merely because it is enabled, and is started at boot only when its state file
says it was on. Without that, stopping a service lasts until the next reboot
and no longer. `allowedUnits` is derived from this list, so the polkit rule
does not need to repeat it.

**Use canonical unit names.** A renamed unit keeps its old name as an alias,
and the two are not interchangeable here: overriding the alias defines a
second, unrelated unit while the real one carries on starting at boot. netpala
resolves aliases to the canonical name via systemd's `Id`, so its own config
may use either, but Nix cannot.

> **If you manage the DNS daemon, clear `networking.nameservers`.** The
> dnscrypt module points it at `127.0.0.1`, which outranks NetworkManager in
> resolvconf. With the daemon toggled off, resolv.conf would still name a dead
> resolver and there would be no DNS at boot:
> ```nix
> networking.nameservers = lib.mkForce [ ];
> ```
> That hands DNS back to NetworkManager, so netpala's per-network setting
> decides — and turning the resolver off moves the profile with it.

`state_file` records the choice so a boot-time unit can replay it. This is
necessary because NixOS cannot use `systemctl enable` — `/etc/systemd/system`
is a read-only symlink into the Nix store, so there is nowhere to write the
`.wants` symlink.

A worked example — a fail-closed nftables ruleset for transparent Tor plus the
NixOS module, polkit rule and boot-time restore unit — is in
[`contrib/tor-transparent/`](contrib/tor-transparent/).

> **Note:** transparent proxying routes packets; it is not equivalent to Tor
> Browser and the Tor Project does not recommend it as a substitute. It does
> nothing about browser fingerprinting and gives you no stream isolation.

---

## ⚙️ Configuration

Netpala supports customizable keybindings through a configuration file located at `~/.config/netpala/config.toml`.

On first run, a default configuration file will be created automatically. You can also copy the example config:

```bash
mkdir -p ~/.config/netpala
cp config.example.toml ~/.config/netpala/config.toml
```

### Keybinding Configuration

All keybindings can be customized in the config file. Example:

```toml
[keybindings]

# Navigation
[keybindings.up]
keys = ["k", "up"]
help = "Up"

[keybindings.down]
keys = ["j", "down"]
help = "Down"

[keybindings.next_pane]
keys = ["tab"]
help = "Next"

[keybindings.prev_pane]
keys = ["shift+tab"]
help = "Prev"

# Actions
[keybindings.select]
keys = ["enter", " "]
help = "Dis/Connect"

[keybindings.remove]
keys = ["backspace", "delete"]
help = "Remove"

[keybindings.scan]
keys = ["s"]
help = "Scan"

[keybindings.toggle_autoconnect]
keys = ["a"]
help = "Auto"

[keybindings.toggle_hidden]
keys = ["h"]
help = "Hidden"

[keybindings.set_dns]
keys = ["d"]
help = "DNS"

[keybindings.set_mac]
keys = ["m"]
help = "MAC"

[keybindings.edit]
keys = ["e"]
help = "Edit"

[keybindings.import_vpn]
keys = ["i"]
help = "Import"

[keybindings.reset_device]
keys = ["r"]
help = "Reset"

[keybindings.help]
keys = ["?"]
help = "Help"

# Application
[keybindings.quit]
keys = ["q", "ctrl+c", "ctrl+q", "ctrl+w"]
help = "Quit"

[keybindings.cancel]
keys = ["esc"]
help = "Cancel"
```

### Available Modifiers and Keys

- **Modifiers**: `ctrl`, `alt`, `shift`
- **Special keys**: `enter`, `space` (use `" "`), `tab`, `backspace`, `delete`, `esc`, `up`, `down`, `left`, `right`
- **Examples**: `"ctrl+c"`, `"shift+tab"`, `"alt+enter"`, `"a"`, `"up"`

Multiple keys can be assigned to the same action by listing them in the `keys` array.

### Color Configuration

You can also customize the application colors in the same config file:

```toml
[colors]
# Default text and UI elements
primary = "#a7abca"        # Light blue-gray

# Active/selected borders
active = "#9cca69"         # Green

# Active/selected text
active_text = "#cda162"    # Orange

# Selection bar background
selection_bg = "#5a6988"   # Darker blue-gray for better contrast

# Inactive/dimmed elements
inactive = "#444a66"       # Dark gray

# Error states
error = "#ff0000"          # Red

# Error text
error_text = "#aa0000"     # Dark red

# Helper text at the bottom of the window
help_text = "#a7abca"      # Light blue-gray

# Example text inside an empty input box
placeholder = "#8a90b8"    # Muted blue-gray
```

Colors can be specified as:
- Hex color codes: `"#a7abca"`
- Terminal color names: `"red"`, `"blue"`, `"green"`, etc.
- ANSI color numbers: `"1"` (red), `"2"` (green), etc.

#### If the placeholder text is hard to read

`placeholder` is the greyed-out example inside an empty input — the
`~/mullvad-se.conf` shown when importing a WireGuard config, the sample address
in the DNS picker, and so on.

It has its own setting because it has to be dim enough to read as *not what you
typed* and bright enough to actually read, and where that lands depends on your
terminal background. **Raise it towards `primary` if it disappears against
yours**; lower it towards `inactive` if it looks like real input:

```toml
[colors]
placeholder = "#a7abca"    # same as primary — maximum contrast
```

The underlying library defaults these to ANSI 240, a dark grey that vanishes on
a dark or mid-grey background. netpala overrides that for every input it has, so
the setting above is the only thing that controls them.

---

## 🚀 Features (So Far)

- Lists available network devices
- Shows known and scanned networks
- VPN pane: connect, disconnect, delete and set auto-connect on saved
  WireGuard and VPN-plugin profiles, with the tunnel endpoint shown
- Import a `wg-quick` WireGuard config, with a summary of what it routes and
  what NetworkManager cannot carry over
- Per-tunnel DNS provider switcher, since a tunnel's own resolvers are what the
  machine uses while it is up
- Says which connection traffic actually leaves by, so a split-tunnel VPN is
  not mistaken for a working one
- Vendor VPN daemons (Mullvad and friends) listed and driven from the same pane
  as NetworkManager profiles
- Add & connect to:
  - WPA-PSK
  - WPA-SAE
  - WPA-Enterprise (EAP)
  - Open Networks
- Force network scan
- Enable/Disable devices
- Toggle auto-connect and hidden per known network
- Per-network DNS provider switcher (DHCP / Cloudflare / Google / DNSCrypt / Custom)
- Optional Security pane for toggling systemd units (transparent Tor, DNSCrypt)
- Communicates with NetworkManager + wpa_supplicant over DBus

---

## 🧩 Implementation Notes

The DBus code was mostly vibe-coded.
It works. I don’t care. If you do care, fork it and figure it out.

---

## 🧾 License

Do What the Fuck You Want To Public License (WTFPL)

---

## ❤️ Closing Thoughts

I built this for myself because I wanted something that just works, and this just works.
If you like it, awesome. If not, feel free to improve it or ignore it entirely.