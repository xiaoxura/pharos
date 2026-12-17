package version

var (
	// Version is the controller (pharos) version.
	Version = "0.1.10"
	// AgentVersion is the standalone agent (pharos-agent) version.
	// Bump only when agent code (cmd/pharos-agent or internal/agent) changes.
	AgentVersion = "0.1.9"
	Commit       = "dev"
)
