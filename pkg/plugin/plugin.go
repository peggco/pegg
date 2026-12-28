package plugin

import (
	"errors"
	json "github.com/goccy/go-json"
	"net/rpc"
	"sync/atomic"

	goplugin "github.com/hashicorp/go-plugin"
)

const ProtocolVersion = 2

type Capability string

const (
	CapabilityTools       Capability = "tools"
	CapabilitySkills      Capability = "skills"
	CapabilityPermissions Capability = "permissions"
	CapabilityCommands    Capability = "commands"
	CapabilityEvents      Capability = "events"
	CapabilityTUI         Capability = "tui"
	CapabilityHooks       Capability = "hooks"
)

var ErrNotSupported = errors.New("plugin: capability not supported")

type Deps struct {
	ConfigJSON []byte
	Options    json.RawMessage
	Workdir    string
	PluginPath string
	DispatchID uint32
}

type ToolSpec struct {
	Name            string
	Description     string
	Parameters      string
	Bundle          string
	Group           string
	ReadOnly        bool
	AlwaysAvailable bool
	Agents          []string
}

type ToolRequest struct {
	Name      string
	Args      string
	TimeoutMS int64
}

type Attachment struct {
	Type      string
	MediaType string
	FileName  string
	Data      string
	Path      string
}

type ToolResult struct {
	Output      string
	Attachments []Attachment
}

type SkillSpec struct {
	Name         string
	Description  string
	WhenToUse    string
	Instructions string
	ArgumentHint string
	Arguments    []string
	AllowedTools []string
	ToolBundles  []string
	Context      string
	Path         string
}

type FlagSpec struct {
	Name      string
	Shorthand string
	Usage     string
	Default   string
	Bool      bool
}

type SlashSpec struct {
	Name            string
	Description     string
	RequiresSession bool
	AllowIdle       bool
	AllowRunning    bool
}

type CommandSpec struct {
	Use      string
	Short    string
	Long     string
	MinArgs  int
	MaxArgs  int
	Flags    []FlagSpec
	Children []CommandSpec
	Slash    *SlashSpec
}

type CommandRequest struct {
	Path  []string
	Args  []string
	Flags map[string]string
}

type CommandResult struct {
	Output string
}

type HookKind string

const (
	HookFilter HookKind = "filter"
	HookAction HookKind = "action"
)

type HookSpec struct {
	Name        string
	Kind        HookKind
	Priority    int
	Description string
}

type HookRequest struct {
	Name      string
	Kind      HookKind
	Value     json.RawMessage
	TimeoutMS int64
	Origin    string
}

type HookResult struct {
	Value   json.RawMessage
	Handled bool
	Outputs []json.RawMessage
	Errors  []string
}

type HookDispatchFunc func(req HookRequest) (*HookResult, error)

type hookDispatcherHolder struct{ fn HookDispatchFunc }

var hookDispatcher atomic.Pointer[hookDispatcherHolder]

func HostDispatcher() HookDispatchFunc {
	if holder := hookDispatcher.Load(); holder != nil {
		return holder.fn
	}
	return nil
}

func SetHostDispatcher(fn HookDispatchFunc) {
	if fn == nil {
		hookDispatcher.Store(nil)
		return
	}
	hookDispatcher.Store(&hookDispatcherHolder{fn: fn})
}

type Event struct {
	Topic   string
	Payload json.RawMessage
}

type TUIField struct {
	ID          string
	Label       string
	Placeholder string
	Value       string
	Secret      bool
	Required    bool
	Options     []string
	ShowWhen    *TUIFieldCondition
}

type TUIFieldCondition struct {
	Field  string
	Values []string
}

type TUIAction struct {
	ID          string
	Label       string
	Description string
	Confirm     bool
	PickerField string
	Fields      []TUIField
}

type TUIMetric struct {
	Label  string
	Value  string
	Detail string
	Badge  string
}

type TUIItem struct {
	ID       string
	Title    string
	Detail   string
	Badge    string
	Disabled bool
	Fields   []TUIField
	Action   string
	Column   string
	Meta     map[string]string
}

type TUISection struct {
	Title string
	Kind  string
	Items []TUIItem
	Note  string
}

type TUIPage struct {
	ID          string
	Title       string
	Description string
	Owner       string
	Layout      string
	Metrics     []TUIMetric
	Sections    []TUISection
	Actions     []TUIAction
	Settings    []TUIField
	SaveAction  string
	Footer      string
}

type TUIActionRequest struct {
	PageID   string
	ActionID string
	Values   map[string]string
}

type TUIActionResult struct {
	Output string
	Page   *TUIPage
}

type Plugin interface {
	Name() string
	Version() string
	Description() string
	Capabilities() []string
	Boot(deps Deps) error

	Tools() ([]ToolSpec, error)
	Skills() ([]SkillSpec, error)
	PermissionRules() (map[string]string, error)
	Commands() ([]CommandSpec, error)
	EventSubscriptions() ([]string, error)
	TUIPages() ([]TUIPage, error)
	Hooks() ([]HookSpec, error)

	ExecuteTool(req ToolRequest) (*ToolResult, error)
	RunCommand(req CommandRequest) (*CommandResult, error)
	OnEvent(event Event) error
	ExecuteTUIAction(req TUIActionRequest) (*TUIActionResult, error)
	ExecuteHook(req HookRequest) (*HookResult, error)
	Close() error
}

type Base struct{}

func (Base) Name() string                                      { return "" }
func (Base) Version() string                                   { return "0.0.0" }
func (Base) Description() string                               { return "" }
func (Base) Capabilities() []string                            { return nil }
func (Base) Boot(Deps) error                                   { return nil }
func (Base) Tools() ([]ToolSpec, error)                        { return nil, nil }
func (Base) Skills() ([]SkillSpec, error)                      { return nil, nil }
func (Base) PermissionRules() (map[string]string, error)       { return nil, nil }
func (Base) Commands() ([]CommandSpec, error)                  { return nil, nil }
func (Base) EventSubscriptions() ([]string, error)             { return nil, nil }
func (Base) TUIPages() ([]TUIPage, error)                      { return nil, nil }
func (Base) Hooks() ([]HookSpec, error)                        { return nil, nil }
func (Base) ExecuteTool(ToolRequest) (*ToolResult, error)      { return nil, ErrNotSupported }
func (Base) RunCommand(CommandRequest) (*CommandResult, error) { return nil, ErrNotSupported }
func (Base) OnEvent(Event) error                               { return nil }
func (Base) ExecuteTUIAction(TUIActionRequest) (*TUIActionResult, error) {
	return nil, ErrNotSupported
}
func (Base) ExecuteHook(HookRequest) (*HookResult, error) { return nil, ErrNotSupported }
func (Base) Close() error                                 { return nil }

func Supports(capabilities []string, wanted Capability) bool {
	if capabilities == nil {
		return true
	}
	for _, capability := range capabilities {
		if capability == string(wanted) {
			return true
		}
	}
	return false
}

var Handshake = goplugin.HandshakeConfig{
	ProtocolVersion:  ProtocolVersion,
	MagicCookieKey:   "PEGG_PLUGIN",
	MagicCookieValue: "pegg",
}

var PluginMap = map[string]goplugin.Plugin{
	"pegg": &PeggPluginRPC{},
}

func Serve(impl Plugin) {
	goplugin.Serve(&goplugin.ServeConfig{
		HandshakeConfig: Handshake,
		Plugins: map[string]goplugin.Plugin{
			"pegg": &PeggPluginRPC{Impl: impl},
		},
	})
}

type PeggPluginRPC struct {
	Impl     Plugin
	Dispatch HookDispatchFunc
}

func (p *PeggPluginRPC) Server(b *goplugin.MuxBroker) (interface{}, error) {
	return &PeggPluginRPCServer{impl: p.Impl, broker: b}, nil
}

func (p *PeggPluginRPC) Client(b *goplugin.MuxBroker, c *rpc.Client) (interface{}, error) {
	client := &PeggPluginRPCClient{client: c}
	if p.Dispatch != nil && b != nil {
		client.dispatchID = hookBrokerID(b)
		go serveHookDispatch(b, client.dispatchID, p.Dispatch)
	}
	return client, nil
}

func hookBrokerID(b *goplugin.MuxBroker) uint32 {
	return 0xF0000000 | (b.NextId() & 0x0FFFFFFF)
}

func serveHookDispatch(b *goplugin.MuxBroker, id uint32, dispatch HookDispatchFunc) {
	conn, err := b.Accept(id)
	if err != nil {
		return
	}
	server := rpc.NewServer()
	if err := server.RegisterName("Plugin", &hookDispatchService{dispatch: dispatch}); err != nil {
		_ = conn.Close()
		return
	}
	server.ServeConn(conn)
}

type hookDispatchService struct {
	dispatch HookDispatchFunc
}

func (s *hookDispatchService) DispatchHook(args *HookRequest, resp *HookResult) error {
	out, err := s.dispatch(*args)
	if err != nil {
		return err
	}
	if out == nil {
		out = &HookResult{}
	}
	*resp = *out
	return nil
}

func NewClientPluginMap(dispatch HookDispatchFunc) map[string]goplugin.Plugin {
	return map[string]goplugin.Plugin{
		"pegg": &PeggPluginRPC{Dispatch: dispatch},
	}
}

type PeggPluginRPCServer struct {
	impl   Plugin
	broker *goplugin.MuxBroker
}

func (s *PeggPluginRPCServer) Name(args interface{}, resp *string) error {
	*resp = s.impl.Name()
	return nil
}

func (s *PeggPluginRPCServer) Version(args interface{}, resp *string) error {
	*resp = s.impl.Version()
	return nil
}

func (s *PeggPluginRPCServer) Description(args interface{}, resp *string) error {
	*resp = s.impl.Description()
	return nil
}

func (s *PeggPluginRPCServer) Capabilities(args interface{}, resp *[]string) error {
	*resp = s.impl.Capabilities()
	return nil
}

func (s *PeggPluginRPCServer) Boot(args *Deps, resp *interface{}) error {
	s.installHookDispatch(args)
	return s.impl.Boot(*args)
}

func (s *PeggPluginRPCServer) installHookDispatch(args *Deps) {
	if args == nil || args.DispatchID == 0 || s.broker == nil {
		return
	}
	conn, err := s.broker.Dial(args.DispatchID)
	if err != nil {
		return
	}
	client := rpc.NewClient(conn)
	origin := s.impl.Name()
	SetHostDispatcher(func(req HookRequest) (*HookResult, error) {
		req.Origin = origin
		var out HookResult
		if err := client.Call("Plugin.DispatchHook", &req, &out); err != nil {
			return nil, err
		}
		return &out, nil
	})
}

func (s *PeggPluginRPCServer) Tools(args interface{}, resp *[]ToolSpec) error {
	out, err := s.impl.Tools()
	if err != nil {
		return err
	}
	*resp = out
	return nil
}

func (s *PeggPluginRPCServer) Skills(args interface{}, resp *[]SkillSpec) error {
	out, err := s.impl.Skills()
	if err != nil {
		return err
	}
	*resp = out
	return nil
}

func (s *PeggPluginRPCServer) PermissionRules(args interface{}, resp *map[string]string) error {
	out, err := s.impl.PermissionRules()
	if err != nil {
		return err
	}
	*resp = out
	return nil
}

func (s *PeggPluginRPCServer) Commands(args interface{}, resp *[]CommandSpec) error {
	out, err := s.impl.Commands()
	if err != nil {
		return err
	}
	*resp = out
	return nil
}

func (s *PeggPluginRPCServer) TUIPages(args interface{}, resp *[]TUIPage) error {
	out, err := s.impl.TUIPages()
	if err != nil {
		return err
	}
	*resp = out
	return nil
}

func (s *PeggPluginRPCServer) Hooks(args interface{}, resp *[]HookSpec) error {
	out, err := s.impl.Hooks()
	if err != nil {
		return err
	}
	*resp = out
	return nil
}

func (s *PeggPluginRPCServer) ExecuteTool(args *ToolRequest, resp *ToolResult) error {
	out, err := s.impl.ExecuteTool(*args)
	if err != nil {
		return err
	}
	if out == nil {
		out = &ToolResult{}
	}
	*resp = *out
	return nil
}

func (s *PeggPluginRPCServer) RunCommand(args *CommandRequest, resp *CommandResult) error {
	out, err := s.impl.RunCommand(*args)
	if err != nil {
		return err
	}
	if out == nil {
		out = &CommandResult{}
	}
	*resp = *out
	return nil
}

func (s *PeggPluginRPCServer) EventSubscriptions(args interface{}, resp *[]string) error {
	out, err := s.impl.EventSubscriptions()
	if err != nil {
		return err
	}
	*resp = out
	return nil
}

func (s *PeggPluginRPCServer) OnEvent(args *Event, resp *interface{}) error {
	return s.impl.OnEvent(*args)
}

func (s *PeggPluginRPCServer) ExecuteTUIAction(args *TUIActionRequest, resp *TUIActionResult) error {
	out, err := s.impl.ExecuteTUIAction(*args)
	if err != nil {
		return err
	}
	if out == nil {
		out = &TUIActionResult{}
	}
	*resp = *out
	return nil
}

func (s *PeggPluginRPCServer) ExecuteHook(args *HookRequest, resp *HookResult) error {
	out, err := s.impl.ExecuteHook(*args)
	if err != nil {
		return err
	}
	if out == nil {
		out = &HookResult{}
	}
	*resp = *out
	return nil
}

func (s *PeggPluginRPCServer) Close(args interface{}, resp *interface{}) error {
	return s.impl.Close()
}

type PeggPluginRPCClient struct {
	client     *rpc.Client
	dispatchID uint32
}

func (c *PeggPluginRPCClient) Name() string {
	var resp string
	if err := c.client.Call("Plugin.Name", new(interface{}), &resp); err != nil {
		return ""
	}
	return resp
}

func (c *PeggPluginRPCClient) Version() string {
	var resp string
	if err := c.client.Call("Plugin.Version", new(interface{}), &resp); err != nil {
		return ""
	}
	return resp
}

func (c *PeggPluginRPCClient) Description() string {
	var resp string
	if err := c.client.Call("Plugin.Description", new(interface{}), &resp); err != nil {
		return ""
	}
	return resp
}

func (c *PeggPluginRPCClient) Capabilities() []string {
	var resp []string
	if err := c.client.Call("Plugin.Capabilities", new(interface{}), &resp); err != nil {
		return nil
	}
	return resp
}

func (c *PeggPluginRPCClient) Boot(deps Deps) error {
	deps.DispatchID = c.dispatchID
	var resp interface{}
	return c.client.Call("Plugin.Boot", &deps, &resp)
}

func (c *PeggPluginRPCClient) Tools() ([]ToolSpec, error) {
	var resp []ToolSpec
	err := c.client.Call("Plugin.Tools", new(interface{}), &resp)
	return resp, err
}

func (c *PeggPluginRPCClient) Skills() ([]SkillSpec, error) {
	var resp []SkillSpec
	err := c.client.Call("Plugin.Skills", new(interface{}), &resp)
	return resp, err
}

func (c *PeggPluginRPCClient) PermissionRules() (map[string]string, error) {
	var resp map[string]string
	err := c.client.Call("Plugin.PermissionRules", new(interface{}), &resp)
	return resp, err
}

func (c *PeggPluginRPCClient) Commands() ([]CommandSpec, error) {
	var resp []CommandSpec
	err := c.client.Call("Plugin.Commands", new(interface{}), &resp)
	return resp, err
}

func (c *PeggPluginRPCClient) TUIPages() ([]TUIPage, error) {
	var resp []TUIPage
	err := c.client.Call("Plugin.TUIPages", new(interface{}), &resp)
	return resp, err
}

func (c *PeggPluginRPCClient) Hooks() ([]HookSpec, error) {
	var resp []HookSpec
	err := c.client.Call("Plugin.Hooks", new(interface{}), &resp)
	return resp, err
}

func (c *PeggPluginRPCClient) ExecuteTool(req ToolRequest) (*ToolResult, error) {
	var resp ToolResult
	if err := c.client.Call("Plugin.ExecuteTool", &req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *PeggPluginRPCClient) RunCommand(req CommandRequest) (*CommandResult, error) {
	var resp CommandResult
	if err := c.client.Call("Plugin.RunCommand", &req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *PeggPluginRPCClient) EventSubscriptions() ([]string, error) {
	var resp []string
	err := c.client.Call("Plugin.EventSubscriptions", new(interface{}), &resp)
	return resp, err
}

func (c *PeggPluginRPCClient) OnEvent(event Event) error {
	var resp interface{}
	return c.client.Call("Plugin.OnEvent", &event, &resp)
}

func (c *PeggPluginRPCClient) ExecuteTUIAction(req TUIActionRequest) (*TUIActionResult, error) {
	var resp TUIActionResult
	if err := c.client.Call("Plugin.ExecuteTUIAction", &req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *PeggPluginRPCClient) ExecuteHook(req HookRequest) (*HookResult, error) {
	var resp HookResult
	if err := c.client.Call("Plugin.ExecuteHook", &req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *PeggPluginRPCClient) Close() error {
	var resp interface{}
	return c.client.Call("Plugin.Close", new(interface{}), &resp)
}
