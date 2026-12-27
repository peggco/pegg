package fixtures

import "time"

const (
	ModelEcho          = "e2e-echo"
	ModelTools         = "e2e-tools"
	ModelEdit          = "e2e-edit"
	ModelShell         = "e2e-shell"
	ModelPermission    = "e2e-permission"
	ModelAsk           = "e2e-ask"
	ModelSubagent      = "e2e-subagent"
	ModelFullTools     = "e2e-full-tools"
	ModelMCP           = "e2e-mcp"
	ModelLSP           = "e2e-lsp"
	ModelWeb           = "e2e-web"
	ModelSlow          = "e2e-slow"
	ModelError         = "e2e-error"
	ModelDecisionAllow = "e2e-decision-allow"
	ModelDecisionDeny  = "e2e-decision-deny"

	ProbeFileName = "probe.txt"
	ProbeContent  = "probe content\n"

	EditedFileName = "e2e_edit.txt"
	EditedContent  = "edited by e2e"

	ShellOutput      = "e2e-shell-ok"
	ShellBashCommand = "printf e2e-shell-ok"

	PermissionProbeFileName = "permission_probe.txt"
	PermissionOutput        = "permission-ok"
	PermissionBashCommand   = "printf permission-ok > permission_probe.txt"

	AskQuestionID   = "e2e-answer"
	AskQuestionText = "What is the E2E answer?"

	SubagentName    = "e2e-explorer"
	SubagentType    = "explorer"
	SubagentFinding = "subagent finding: 42"

	MCPServerName   = "mock"
	MCPToolName     = "e2e_echo"
	MCPFullToolName = MCPServerName + "__" + MCPToolName
	MCPInput        = "e2e-mcp"
	MCPOutput       = "echo: e2e-mcp"

	LSPProbeFileName = "lsp_probe.go"
	LSPProbeContent  = "package main\n\nfunc main() {}\n"

	FullToolsFile        = "e2e_full_tools.txt"
	FullToolsContent     = "full tools ok"
	FullToolsSkill       = "e2e-skill"
	FullToolsBashOutput  = "full-tools-ok"
	FullToolsBashCommand = "printf full-tools-ok"

	EchoReasoning = "e2e reasoning"

	SlowInitialContent = "E2E slow start"
	SlowFinalContent   = "E2E slow done"
	SlowDelay          = 4 * time.Second

	ErrorStatusMessage = "rate limited"
	RetrySuccessText   = "E2E retry ok"
)

var scenarioModels = []string{
	ModelEcho,
	ModelTools,
	ModelEdit,
	ModelShell,
	ModelPermission,
	ModelAsk,
	ModelSubagent,
	ModelFullTools,
	ModelMCP,
	ModelLSP,
	ModelWeb,
	ModelSlow,
	ModelError,
}

var decisionModelIDs = []string{
	ModelDecisionAllow,
	ModelDecisionDeny,
}

func ModelNames() []string {
	out := make([]string, 0, len(scenarioModels)+len(decisionModelIDs))
	out = append(out, scenarioModels...)
	out = append(out, decisionModelIDs...)
	return out
}
