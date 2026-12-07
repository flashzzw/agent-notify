package notify

import (
	"crypto/sha256"
	_ "embed"
	"fmt"

	"github.com/flashzzw/agent-notify/internal/config"
)

// Embed the existing notification artwork so standalone binaries work offline.
//
//go:embed icons/codex.png
var codexIcon []byte

//go:embed icons/claude.png
var claudeIcon []byte

//go:embed icons/omo.png
var omoIcon []byte

//go:embed icons/zcode.png
var zcodeIcon []byte

//go:embed icons/grok.png
var grokIcon []byte

//go:embed icons/droid.png
var droidIcon []byte

//go:embed icons/antigravity.png
var antigravityIcon []byte

var embeddedAgentIcons = map[string][]byte{
	"claude":      claudeIcon,
	"codex":       codexIcon,
	"omo":         omoIcon,
	"zcode":       zcodeIcon,
	"grok":        grokIcon,
	"droid":       droidIcon,
	"antigravity": antigravityIcon,
}

type desktopIdentity struct {
	AppID       string
	DisplayName string
	IconFile    string
	Icon        []byte
}

func identityForAgent(agent string) desktopIdentity {
	identity := desktopIdentity{AppID: "AgentNotify.Desktop", DisplayName: "Agent Notify"}
	if spec, ok := config.LookupAgent(agent); ok {
		if spec.DesktopAppSuffix != "" {
			identity.AppID += "." + spec.DesktopAppSuffix
		}
		if spec.DesktopName != "" {
			identity.DisplayName = spec.DesktopName
		}
		identity.Icon = embeddedAgentIcons[spec.ID]
	}
	if len(identity.Icon) > 0 {
		// A content-based name lets existing notifications keep their old icon
		// while an update installs new artwork without rewriting a cached file.
		identity.IconFile = fmt.Sprintf("%x.png", sha256.Sum256(identity.Icon))
	}
	return identity
}
