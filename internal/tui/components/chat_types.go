package components

import (
	"time"

	"github.com/peggco/pegg/internal/llm"
)

type ItemKind int

const (
	ItemUser ItemKind = iota
	ItemAssistant
	ItemThinking
	ItemTool
	ItemSubagent
	ItemFinished
	ItemError
	ItemCompaction
	ItemCompactionDivider
	ItemNotice
	ItemUsage
)

type ChatItem struct {
	Kind ItemKind
	ID   string

	MsgID        string
	MsgSessionID string

	Text      string
	Reasoning string

	ToolName     string
	ToolArgs     string
	ToolOutput   string
	ToolPartial  string
	ToolErr      string
	ToolDone     bool
	Diff         []DiffHunk
	WriteContent string
	Activity     string

	ToolTaskName       string
	ToolTaskType       string
	ToolTaskPrompt     string
	ToolTaskBackground bool
	ToolTaskAgentID    string
	ToolTaskStatus     string
	ToolTaskUsage      llm.Usage
	TaskStartedAt      time.Time

	AgentID          string
	SubagentName     string
	SubagentStatus   string
	SubagentTask     string
	SubagentOutput   string
	SubagentUsage    llm.Usage
	SubagentActivity string

	Attachments []llm.Attachment

	Duration time.Duration
	Expanded bool

	Usage *UsageCard
}

type UsageCard struct {
	Provider       string
	Model          string
	InputTokens    int
	OutputTokens   int
	TotalTokens    int
	Cost           float64
	ContextWindow  int
	ContextPercent float64
	Limits         []UsageLimitWindow
	AnimationStart time.Duration
}

type UsageLimitWindow struct {
	Window  string
	Percent float64
}

type flatItem struct {
	ItemIdx int
	Start   int
	End     int

	action   flatAction
	groupKey string
	item     *ChatItem
}

type flatAction int

const (
	flatActionItem flatAction = iota
	flatActionGroup
	flatActionGroupRow
)

type ChatHistoryMode string

const (
	ChatHistoryDetailed ChatHistoryMode = "detailed"
	ChatHistoryCompact  ChatHistoryMode = "compact"
)

func ParseChatHistoryMode(mode string) ChatHistoryMode {
	if ChatHistoryMode(mode) == ChatHistoryDetailed {
		return ChatHistoryDetailed
	}
	return ChatHistoryCompact
}

type compactGroupCacheKey struct {
	first  *ChatItem
	length int
	width  int
	open   bool
	live   bool
}

type compactGroupRowRender struct {
	open        bool
	row         Line
	detailLines []Line
	boxes       []fileBox
}

type compactGroupRender struct {
	header Line
	rows   []compactGroupRowRender
}

type Chat struct {
	items       []*ChatItem
	scroll      int
	autoScroll  bool
	wasAtBottom bool
	back        bool
	hasMore     bool

	historyMode ChatHistoryMode
	openGroups  map[string]bool
	openRows    map[*ChatItem]bool

	onActivate        func(*ChatItem)
	onOpenFile        func(path string)
	onBack            func()
	onLoadMore        func()
	onSubagentHistory func(agentID string)

	flat       []Line
	flatItems  []flatItem
	flatRev    int
	itemCursor int
	follow     bool
	now        time.Duration
	animLast   time.Time
	animFrame  time.Time

	indicatorX0, indicatorX1, indicatorY int
	indicatorVisible                     bool
	backX0, backX1, backY                int
	backVisible                          bool

	historyButtons map[int]string
	fileButtons    map[int]string

	lastWidth   int
	lastVisible int

	cache      [][]Line
	cacheWidth int
	dirty      bool

	hasLiveCache    bool
	hasLiveValid    bool
	trailThinkStart int
	trailThinkValid bool

	itemIndex map[*ChatItem]int

	compactCacheWidth    int
	compactGroupCache    map[compactGroupCacheKey]*compactGroupRender
	compactGroupByFirst  map[*ChatItem]compactGroupCacheKey
	compactGroupMembers  map[*ChatItem]compactGroupCacheKey
	compactGroupRenders  int
	compactRowRenders    int
	compactDetailRenders int

	selActive  bool
	selStart   selPos
	selEnd     selPos
	mouseDown  bool
	mouseStart selPos
	dragged    bool

	hscroll         map[*ChatItem]int
	itemMaxWidth    map[*ChatItem]int
	itemTableBounds map[*ChatItem][]int
	tableHintOn     bool
	tableLeftX0     int
	tableLeftX1     int
	tableLeftY      int
	tableLeftOn     bool
	tableRightX0    int
	tableRightX1    int
	tableRightY     int
	tableRightOn    bool
}

type selPos struct {
	line int
	cell int
}
