package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/debian-network-tui/debian-network-tui/internal/aptsources"
	"github.com/debian-network-tui/debian-network-tui/internal/bootstrap"
	"github.com/debian-network-tui/debian-network-tui/internal/interfaces"
	"github.com/debian-network-tui/debian-network-tui/internal/netdev"
	"github.com/debian-network-tui/debian-network-tui/internal/packages"
	"github.com/debian-network-tui/debian-network-tui/internal/sshsetup"
)

type screen int

const (
	screenMenu screen = iota
	screenEditList
	screenAddType
	screenEditForm
	screenDNS
	screenActivate
	screenDeactivate
	screenConfirm
	screenMessage
	screenBootLog
)

type confirmAction int

const (
	confirmNone confirmAction = iota
	confirmDelete
	confirmSave
	confirmActivate
	confirmDeactivate
	confirmRestartNetworking
	confirmClearAll
	confirmInstallDebs
	confirmClearAptSources
	confirmApplyAptSources
	confirmSaveDNS
	confirmApplyDNSFile
	confirmSetupSSH
	confirmOneShot
	confirmActivateAllDown
)

// downActivation is a staged auto-start fix for one DOWN interface.
type downActivation struct {
	conn   *interfaces.Connection
	create bool // true when the connection is newly created
}

// Options controls optional runtime behaviour, loaded from debian-network-tui.conf.
type Options struct {
	// AutoRestartNetworking restarts the networking service after a connection save.
	AutoRestartNetworking bool
	// StartupNotice is displayed once in the status line on startup.
	StartupNotice string
}

// Model is the root Bubble Tea model.
type Model struct {
	cfgPath string
	opts    Options
	file    *interfaces.File
	screen  screen
	width   int
	height  int

	menuIdx   int
	listIdx   int
	addTypeIdx int
	formFocus int
	actIdx    int

	conns    []*interfaces.Connection
	devices  []netdev.Device
	editConn *interfaces.Connection
	editNew  bool

	pendingUp []downActivation
	editType  interfaces.ConnType
	inputs    []textinput.Model

	autoOn      bool
	hotplugOn   bool
	ipv4Method  int
	ipv6Method  int
	bondModeIdx int
	// gatewayAuto is true while the IPv4 gateway is auto-derived from the
	// address/netmask. Editing the gateway field switches it to manual.
	gatewayAuto bool

	// Bond slave picker (checklist of UP / already-selected NICs).
	bondCandidates []string
	bondSelected   map[string]bool
	bondSlaveIdx   int

	// VLAN parent picker (single-select from UP NICs / bonds).
	vlanParentCandidates []string
	vlanParentSelected   string
	vlanParentIdx        int

	pendingDebs   []string
	pendingDebDir string

	pendingAptCfgs []aptsources.LocalConfig
	pendingAptDir  string

	pendingDNSFiles []string
	pendingDNSDir   string
	pendingDNSDest  string
	pendingDNSBack  screen

	pendingSSHDir   string
	pendingSSHDebs  []string
	pendingSSHPub   string
	pendingSSHMethod string // "local-deb" or "apt" preview

	pendingBoot *bootstrap.Plan
	bootLog     []string
	bootScroll  int
	bootDone    bool
	bootErr     error

	dnsInputs  []textinput.Model
	dnsFocus   int
	dnsPath    string
	dnsSymlink string
	dnsWarn    string

	status   string
	errMsg   string
	confirm  confirmAction
	confirmN string
	msgTitle string
	msgBody  string
	msgBack  screen

	quit bool
}

var menuItems = []string{
	"Edit a connection",
	"Edit DNS (/etc/resolv.conf)",
	"Apply DNS from file (overwrite)",
	"Activate a connection",
	"Deactivate a connection",
	"Restart networking",
	"Clear all connections",
	"Install ifenslave/vlan/net-tools (.deb)",
	"Clear apt sources",
	"Apply apt sources from file",
	"Configure SSH server (root key)",
	"One-shot setup (DNS, apt, bond/vlan, SSH)",
	"Quit",
}

var addTypeItems = []string{
	"Ethernet",
	"VLAN (on ethernet or bond)",
	"Bond (bonding)",
}

var ipv4Methods = []string{"dhcp", "static", "manual", "disabled"}
var ipv6Methods = []string{"disabled", "dhcp", "static", "auto"}
var bondModes = []string{
	"active-backup",
	"802.3ad",
	"balance-rr",
	"balance-xor",
	"broadcast",
	"balance-tlb",
	"balance-alb",
}

func New(cfgPath string, opts Options) Model {
	m := Model{
		cfgPath: cfgPath,
		opts:    opts,
		screen:  screenMenu,
		status:  opts.StartupNotice,
	}
	m.reload()
	return m
}

func (m *Model) reload() {
	f, err := interfaces.Load(m.cfgPath)
	if err != nil {
		m.errMsg = err.Error()
		m.file = &interfaces.File{Path: m.cfgPath}
		m.conns = nil
	} else {
		m.file = f
		m.conns = f.Connections()
		m.errMsg = ""
	}
	devs, err := netdev.ListDevices()
	if err != nil {
		m.devices = nil
	} else {
		m.devices = devs
	}
	names := make([]string, 0, len(m.devices))
	for _, d := range m.devices {
		names = append(names, d.Name)
	}
	m.conns = interfaces.MergeWithDevices(m.conns, names)
}

func (m Model) Init() tea.Cmd {
	return textinput.Blink
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case bootLogMsg:
		return m.handleBootLogMsg(msg)
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil
	case tea.KeyMsg:
		if m.quit {
			return m, tea.Quit
		}
		switch m.screen {
		case screenMenu:
			return m.updateMenu(msg)
		case screenEditList:
			return m.updateEditList(msg)
		case screenAddType:
			return m.updateAddType(msg)
		case screenEditForm:
			return m.updateEditForm(msg)
		case screenDNS:
			return m.updateDNSForm(msg)
		case screenActivate:
			return m.updateActList(msg, true)
		case screenDeactivate:
			return m.updateActList(msg, false)
		case screenConfirm:
			return m.updateConfirm(msg)
		case screenMessage:
			return m.updateMessage(msg)
		case screenBootLog:
			return m.updateBootLog(msg)
		}
	}
	return m, nil
}

func (m Model) View() string {
	var body string
	switch m.screen {
	case screenMenu:
		body = m.viewMenu()
	case screenEditList:
		body = m.viewEditList()
	case screenAddType:
		body = m.viewAddType()
	case screenEditForm:
		body = m.viewEditForm()
	case screenDNS:
		body = m.viewDNSForm()
	case screenActivate:
		body = m.viewActList(true)
	case screenDeactivate:
		body = m.viewActList(false)
	case screenConfirm:
		body = m.viewConfirm()
	case screenMessage:
		body = m.viewMessage()
	case screenBootLog:
		body = m.viewBootLog()
	default:
		body = "Unknown screen"
	}

	header := titleStyle.Render("debian-network-tui") + "  " +
		subtleStyle.Render("Manage /etc/network/interfaces · Debian 11–13")
	footer := m.viewFooter()
	status := ""
	if m.status != "" {
		status = statusStyle.Render(m.status)
	}
	if m.errMsg != "" && m.screen == screenMenu {
		status = errorStyle.Render(m.errMsg)
	}

	return lipgloss.JoinVertical(lipgloss.Left,
		header,
		"",
		body,
		"",
		status,
		footer,
	)
}

func (m Model) viewFooter() string {
	hints := map[screen]string{
		screenMenu:       "Up/Down select  Enter confirm  q quit",
		screenEditList:   "Up/Down select  Enter edit  a add  d delete  u activate all down  Esc back",
		screenAddType:    "Up/Down select  Enter confirm  Esc back",
		screenEditForm:   "Tab next field  Space toggle  Left/Right change  Ctrl+S save  Esc cancel",
		screenDNS:        "Tab next field  Ctrl+S save  Esc cancel",
		screenActivate:   "Up/Down select  Enter activate  Esc back",
		screenDeactivate: "Up/Down select  Enter deactivate  Esc back",
		screenConfirm:    "y confirm  n/Esc cancel",
		screenMessage:    "Enter/Esc back",
		screenBootLog:    "Up/Down scroll log  Enter/Esc back (when done)",
	}
	h := hints[m.screen]
	path := subtleStyle.Render(m.cfgPath)
	devHint := subtleStyle.Render(fmt.Sprintf("%d system interfaces", len(m.devices)))
	if m.opts.AutoRestartNetworking {
		devHint += subtleStyle.Render("  ·  auto-restart on save")
	}
	return footerStyle.Render(h) + "\n" + path + "  " + devHint
}

func (m Model) updateMenu(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "up", "k":
		if m.menuIdx > 0 {
			m.menuIdx--
		}
	case "down", "j":
		if m.menuIdx < len(menuItems)-1 {
			m.menuIdx++
		}
	case "enter", " ":
		switch m.menuIdx {
		case 0:
			m.reload()
			m.listIdx = 0
			m.screen = screenEditList
		case 1:
			return m, m.startDNSForm()
		case 2:
			m.beginApplyDNSFromFile()
		case 3:
			m.reload()
			m.actIdx = 0
			m.screen = screenActivate
		case 4:
			m.reload()
			m.actIdx = 0
			m.screen = screenDeactivate
		case 5:
			m.confirm = confirmRestartNetworking
			m.screen = screenConfirm
		case 6:
			m.confirm = confirmClearAll
			m.screen = screenConfirm
		case 7:
			dir, err := packages.SelfDir()
			if err != nil {
				m.showMsg("Install failed", err.Error(), screenMenu)
				return m, nil
			}
			found, err := packages.FindBondVLANDebs(dir)
			if err != nil {
				m.showMsg("Install failed", err.Error(), screenMenu)
				return m, nil
			}
			if miss := found.MissingRequired(); len(miss) > 0 {
				detail := fmt.Sprintf("Searched: %s\n", dir)
				for _, p := range miss {
					detail += "Missing: " + p + "\n"
				}
				if n := len(found.Found()); n > 0 {
					detail += "Partial matches found, but ifenslave, vlan, and net-tools are all required."
				} else {
					detail += "Place ifenslave, vlan, and net-tools .deb files next to this binary."
				}
				m.showMsg("Packages not found", detail, screenMenu)
				return m, nil
			}
			m.pendingDebDir = dir
			m.pendingDebs = found.Found()
			m.confirm = confirmInstallDebs
			m.screen = screenConfirm
		case 8:
			m.confirm = confirmClearAptSources
			m.screen = screenConfirm
		case 9:
			dir, err := packages.SelfDir()
			if err != nil {
				m.showMsg("Apply failed", err.Error(), screenMenu)
				return m, nil
			}
			cfgs, err := aptsources.FindLocalConfigs(dir)
			if err != nil {
				m.showMsg("Apply failed", err.Error(), screenMenu)
				return m, nil
			}
			if len(cfgs) == 0 {
				m.showMsg("No apt source files",
					fmt.Sprintf("Searched: %s\n\nPlace one of:\n  sources.list\n  apt-sources.list\n  *.list / *.sources\n  sources.list.d/*\nnext to this binary.\nSee examples/sources.list", dir),
					screenMenu)
				return m, nil
			}
			m.pendingAptDir = dir
			m.pendingAptCfgs = cfgs
			m.confirm = confirmApplyAptSources
			m.screen = screenConfirm
		case 10:
			dir, err := packages.SelfDir()
			if err != nil {
				m.showMsg("SSH setup failed", err.Error(), screenMenu)
				return m, nil
			}
			rc, err := sshsetup.LoadRootConf(dir)
			if err != nil {
				m.showMsg("SSH setup failed", err.Error()+"\n\nSee examples/ssh-root.conf and examples/root.pub", screenMenu)
				return m, nil
			}
			bundle, err := sshsetup.FindSSHDebBundle(dir)
			if err != nil {
				m.showMsg("SSH setup failed", err.Error(), screenMenu)
				return m, nil
			}
			if bundle.HasServer() {
				if miss := bundle.MissingDeps(); len(miss) > 0 {
					m.showMsg("SSH local packages incomplete",
						fmt.Sprintf("Found openssh-server .deb but missing dependencies in:\n%s\n\n%s\n\nPlace matching .deb files (same suite/version as openssh-server):\n  openssh-client\n  openssh-sftp-server\n  runit-helper\n  libssl3\n  libwrap0",
							dir, strings.Join(miss, "\n")),
						screenMenu)
					return m, nil
				}
				m.pendingSSHDebs = bundle.InstallOrder()
				m.pendingSSHMethod = "local .deb (server + deps)"
			} else {
				m.pendingSSHDebs = nil
				m.pendingSSHMethod = "apt-get install openssh-server"
			}
			m.pendingSSHDir = dir
			m.pendingSSHPub = rc.PubkeyFile
			m.confirm = confirmSetupSSH
			m.screen = screenConfirm
		case 11:
			m.beginOneShotSetup()
		case 12:
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m Model) viewMenu() string {
	var b strings.Builder
	b.WriteString(sectionStyle.Render("Main Menu") + "\n\n")
	for i, item := range menuItems {
		cursor := "  "
		style := itemStyle
		if i == m.menuIdx {
			cursor = "> "
			style = selectedStyle
		}
		b.WriteString(style.Render(cursor+item) + "\n")
	}
	return b.String()
}

func (m Model) updateEditList(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		m.screen = screenMenu
		m.status = ""
	case "up", "k":
		if m.listIdx > 0 {
			m.listIdx--
		}
	case "down", "j":
		if m.listIdx < len(m.conns)-1 {
			m.listIdx++
		}
	case "a":
		m.addTypeIdx = 0
		m.screen = screenAddType
	case "d":
		if len(m.conns) == 0 {
			return m, nil
		}
		c := m.conns[m.listIdx]
		if c.Name == "lo" {
			m.status = "Cannot delete lo interface"
			return m, nil
		}
		if !c.Configured() {
			m.status = "Interface is not configured yet"
			return m, nil
		}
		m.confirm = confirmDelete
		m.confirmN = c.Name
		m.screen = screenConfirm
	case "u":
		plan := m.downActivationPlan()
		if len(plan) == 0 {
			m.status = "No DOWN interfaces need auto-start config"
			return m, nil
		}
		m.pendingUp = plan
		m.confirm = confirmActivateAllDown
		m.screen = screenConfirm
	case "enter", " ":
		if len(m.conns) == 0 {
			m.addTypeIdx = 0
			m.screen = screenAddType
			return m, nil
		}
		c := m.conns[m.listIdx]
		if !c.Configured() {
			// Start ethernet form prefilled with device name
			nc := interfaces.NewConnection(c.Name)
			nc.AllowHotplug = true
			return m, m.startEditForm(nc, true, interfaces.TypeEthernet)
		}
		return m, m.startEditForm(cloneConn(c), false, c.Type())
	}
	return m, nil
}

// newBondConnection builds the stub used by the Add Bond form. Bond mode is
// left unset so the form's default (bondModes[0], active-backup) applies.
func newBondConnection() *interfaces.Connection {
	return &interfaces.Connection{
		Name: "bond0",
		Auto: true,
		IPv4: &interfaces.Iface{
			Name:   "bond0",
			Family: interfaces.FamilyInet,
			Method: interfaces.MethodManual,
			Options: []interfaces.Option{
				{Key: "bond-miimon", Value: "100"},
				{Key: "bond-slaves", Value: ""},
			},
		},
	}
}

// downActivationPlan stages auto-start config for DOWN plain ethernet NICs.
// Loopback, interfaces already up, bond/VLAN/bridge devices, bond slaves and
// connections that already auto-start are skipped.
func (m Model) downActivationPlan() []downActivation {
	var plan []downActivation
	for _, d := range m.devices {
		if d.IsLoop || d.Name == "" || strings.EqualFold(d.State, "up") || netdev.IsUp(d.Name) {
			continue
		}
		if d.Kind != "" && d.Kind != "ethernet" {
			continue
		}
		c := m.connByName(d.Name)
		if c != nil && c.Configured() {
			if c.Type() != interfaces.TypeEthernet || hasBondMaster(c) || c.Auto {
				continue
			}
			cp := cloneConn(c)
			cp.Auto = true
			plan = append(plan, downActivation{conn: cp})
			continue
		}
		nc := interfaces.NewConnection(d.Name)
		nc.Auto = true
		nc.AllowHotplug = false
		nc.EnsureIPv4(interfaces.MethodManual)
		plan = append(plan, downActivation{conn: nc, create: true})
	}
	return plan
}

func (m Model) connByName(name string) *interfaces.Connection {
	for _, c := range m.conns {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func hasBondMaster(c *interfaces.Connection) bool {
	if c == nil {
		return false
	}
	if c.IPv4 != nil && c.IPv4.GetOption("bond-master") != "" {
		return true
	}
	return c.IPv6 != nil && c.IPv6.GetOption("bond-master") != ""
}

func (m Model) viewEditList() string {
	var b strings.Builder
	b.WriteString(sectionStyle.Render("Edit a connection") + "\n\n")
	if len(m.conns) == 0 {
		b.WriteString(subtleStyle.Render("  (No interfaces — press a to add)") + "\n")
		return b.String()
	}
	for i, c := range m.conns {
		cursor := "  "
		style := itemStyle
		if i == m.listIdx {
			cursor = "> "
			style = selectedStyle
		}
		ctype := string(c.Type())
		if !c.Configured() {
			ctype = "unconfigured"
		}
		state := "-"
		addrs := ""
		for _, d := range m.devices {
			if d.Name == c.Name {
				state = strings.ToUpper(d.State)
				if state == "" {
					state = "?"
				}
				addrs = strings.Join(d.Addrs, " ")
				if d.Kind != "" && !c.Configured() {
					ctype = d.Kind
				}
				break
			}
		}
		v4 := string(c.IPv4Method())
		if v4 == "" {
			v4 = "-"
		}
		line := fmt.Sprintf("%s%-14s %-12s %-6s inet:%-7s %s",
			cursor, c.Name, ctype, state, v4, addrs)
		b.WriteString(style.Render(line) + "\n")
	}
	return b.String()
}

func (m Model) updateAddType(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		m.screen = screenEditList
	case "up", "k":
		if m.addTypeIdx > 0 {
			m.addTypeIdx--
		}
	case "down", "j":
		if m.addTypeIdx < len(addTypeItems)-1 {
			m.addTypeIdx++
		}
	case "enter", " ":
		switch m.addTypeIdx {
		case 0:
			return m, m.startEditForm(interfaces.NewConnection(""), true, interfaces.TypeEthernet)
		case 1:
			c := interfaces.NewConnection("")
			return m, m.startEditForm(c, true, interfaces.TypeVLAN)
		case 2:
			return m, m.startEditForm(newBondConnection(), true, interfaces.TypeBond)
		}
	}
	return m, nil
}

func (m Model) viewAddType() string {
	var b strings.Builder
	b.WriteString(sectionStyle.Render("Add connection — choose type") + "\n\n")
	for i, item := range addTypeItems {
		cursor := "  "
		style := itemStyle
		if i == m.addTypeIdx {
			cursor = "> "
			style = selectedStyle
		}
		b.WriteString(style.Render(cursor+item) + "\n")
	}
	b.WriteString("\n")
	b.WriteString(subtleStyle.Render("  VLAN parent can be ethX or bondX (VLAN on bond).") + "\n")
	return b.String()
}

func cloneConn(c *interfaces.Connection) *interfaces.Connection {
	if c == nil {
		return nil
	}
	cp := *c
	if c.IPv4 != nil {
		v := *c.IPv4
		v.Options = append([]interfaces.Option{}, c.IPv4.Options...)
		cp.IPv4 = &v
	}
	if c.IPv6 != nil {
		v := *c.IPv6
		v.Options = append([]interfaces.Option{}, c.IPv6.Options...)
		cp.IPv6 = &v
	}
	return &cp
}

func (m Model) deviceNamesHint() string {
	var names []string
	for _, d := range m.devices {
		if d.IsLoop {
			continue
		}
		names = append(names, d.Name)
	}
	if len(names) == 0 {
		return "(no system interfaces detected)"
	}
	if len(names) > 8 {
		return strings.Join(names[:8], " ") + " ..."
	}
	return strings.Join(names, " ")
}
