package permissions

import "github.com/oliverames/ames-unifi-mcp/internal/config"

type Action int

const (
	ActionRead Action = iota
	ActionCreate
	ActionUpdate
	ActionDelete
	ActionExecute
)

type Category string

const (
	CatDevices  Category = "devices"
	CatClients  Category = "clients"
	CatNetworks Category = "networks"
	CatWLAN     Category = "wlan"
	CatFirewall Category = "firewall"
	CatVPN      Category = "vpn"
	CatRouting  Category = "routing"
	CatQoS      Category = "qos"
	CatStats    Category = "stats"
	CatEvents   Category = "events"
	CatSystem   Category = "system"
	CatHotspot  Category = "hotspot"
	CatPoE      Category = "poe"
	CatDPI      Category = "dpi"
	CatBackup   Category = "backup"
	CatSettings Category = "settings"
)

type Checker struct {
	profile config.PermissionProfile
}

func NewChecker(profile config.PermissionProfile) *Checker {
	return &Checker{profile: profile}
}

func (c *Checker) Allowed(cat Category, action Action) bool {
	if action == ActionRead {
		return true
	}

	switch c.profile {
	case config.PermReadOnly:
		return false
	case config.PermStandard:
		return c.standardAllowed(cat, action)
	case config.PermAdmin:
		return true
	}
	return false
}

func (c *Checker) standardAllowed(cat Category, action Action) bool {
	switch cat {
	case CatBackup:
		return action == ActionRead
	case CatSystem:
		return false
	case CatFirewall:
		return action != ActionDelete
	case CatPoE:
		return false
	default:
		return true
	}
}

func (c *Checker) ProfileName() string {
	switch c.profile {
	case config.PermReadOnly:
		return "read-only"
	case config.PermStandard:
		return "standard"
	case config.PermAdmin:
		return "admin"
	}
	return "unknown"
}
