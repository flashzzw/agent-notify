package notify

import "github.com/flashzzw/agent-notify/internal/config"

func FormatTitle(agent, event string) string {
	return appDisplayName(agent) + " " + eventDisplayName(event)
}

func DefaultBody(event string) string {
	return config.EventDefaultBody(event)
}

func appDisplayName(agent string) string {
	return config.AgentName(agent)
}

func eventDisplayName(event string) string {
	return config.EventDisplayName(event)
}
