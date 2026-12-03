package tui

import (
	"testing"

	"github.com/charmbracelet/bubbles/textinput"

	"github.com/debian-network-tui/debian-network-tui/internal/interfaces"
)

func TestNormalizeBondForVLAN(t *testing.T) {
	c := &interfaces.Connection{
		Name: "bond0",
		IPv4: &interfaces.Iface{
			Name:   "bond0",
			Family: interfaces.FamilyInet,
			Method: interfaces.MethodStatic,
			Options: []interfaces.Option{
				{Key: "bond-slaves", Value: "eth0 eth1"},
				{Key: "bond-mode", Value: "802.3ad"},
				{Key: "address", Value: "10.0.0.2"},
				{Key: "gateway", Value: "10.0.0.1"},
			},
		},
		IPv6: &interfaces.Iface{Name: "bond0", Family: interfaces.FamilyInet6, Method: interfaces.MethodDHCP},
	}

	normalizeBondForVLAN(c)

	if c.IPv4 == nil || c.IPv4.Method != interfaces.MethodManual {
		t.Fatalf("bond must become inet manual: %+v", c.IPv4)
	}
	if c.IPv6 != nil {
		t.Fatal("IPv6 settings should move to the VLAN child")
	}
	if !c.Auto {
		t.Fatal("bond must auto-start")
	}
	if got := c.IPv4.GetOption("bond-slaves"); got != "eth0 eth1" {
		t.Fatalf("bond-slaves = %q", got)
	}
	if got := c.IPv4.GetOption("bond-mode"); got != "802.3ad" {
		t.Fatalf("bond-mode = %q", got)
	}
	if got := c.IPv4.GetOption("address"); got != "" {
		t.Fatalf("address should be removed from the bond, got %q", got)
	}
	if got := c.Type(); got != interfaces.TypeBond {
		t.Fatalf("type = %s, want bond", got)
	}
}

func TestBuildBondVLANFromForm(t *testing.T) {
	newModel := func() *Model {
		m := &Model{ipv4Method: 1, inputs: make([]textinput.Model, inCount)}
		m.inputs[inAddress].SetValue("10.10.10.2")
		m.inputs[inNetmask].SetValue("255.255.255.0")
		m.inputs[inGateway].SetValue("10.10.10.1")
		return m
	}

	m := newModel()
	m.inputs[inBondVLANID].SetValue("100")
	vlan, err := m.buildBondVLANFromForm("bond0")
	if err != nil {
		t.Fatalf("buildBondVLANFromForm: %v", err)
	}
	if vlan == nil {
		t.Fatal("expected a VLAN connection")
	}
	if vlan.Name != "bond0.100" {
		t.Fatalf("name = %q", vlan.Name)
	}
	if !vlan.Auto {
		t.Fatal("VLAN must auto-start")
	}
	if got := vlan.IPv4.GetOption("vlan-raw-device"); got != "bond0" {
		t.Fatalf("vlan-raw-device = %q", got)
	}
	if got := vlan.IPv4.GetOption("vlan_id"); got != "100" {
		t.Fatalf("vlan_id = %q", got)
	}
	if got := vlan.IPv4.GetOption("address"); got != "10.10.10.2" {
		t.Fatalf("address = %q", got)
	}

	m = newModel()
	if vlan, err := m.buildBondVLANFromForm("bond0"); err != nil || vlan != nil {
		t.Fatalf("empty VLAN ID should be a no-op, got %v, %v", vlan, err)
	}

	m = newModel()
	m.inputs[inBondVLANID].SetValue("4095")
	if _, err := m.buildBondVLANFromForm("bond0"); err == nil {
		t.Fatal("expected an error for VLAN ID 4095")
	}
}