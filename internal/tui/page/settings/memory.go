package settings

import (
	"fmt"
	"math"

	"github.com/gdamore/tcell/v2"

	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/decision"
	"github.com/peggco/pegg/internal/tui/components"
	"github.com/peggco/pegg/internal/tui/i18n"
	"github.com/peggco/pegg/internal/tui/layout"
	"github.com/peggco/pegg/internal/tui/styles"
)

type memoryFocus int

const (
	memoryFocusEnabled memoryFocus = iota
	memoryFocusObserver
	memoryFocusRelevance
	memoryFocusThreshold
	memoryFocusBudget
	memoryFocusMaxResults
	memoryFocusConsolidate
	memoryFocusEntries
	memoryFocusLastEntry
	memoryFocusClear
)

type memoryPick struct {
	provider string
	model    string
	gate     string
}

type memoryTab struct {
	settings *Settings
	focus    memoryFocus

	enabled     bool
	provider    string
	model       string
	relProvider string
	relModel    string
	gate        string
	threshold   float64
	budget      int
	maxResults  int
	consolidate bool
	entries     int
	lastEntry   string
	loaded      bool
}

func newMemoryTab(s *Settings) *memoryTab {
	return &memoryTab{settings: s}
}

func (t *memoryTab) loadIfNeeded() {
	if t.loaded {
		return
	}
	t.loaded = true
	t.threshold = config.DefaultMemoryThreshold
	t.budget = config.DefaultMemoryBudget
	t.maxResults = config.DefaultMemoryMaxResults
	t.consolidate = true
	t.enabled = true
	t.gate = config.GateAuto
	if t.settings.deps.Config != nil && t.settings.deps.Config.Memory != nil {
		m := t.settings.deps.Config.Memory
		t.enabled = m.Enabled
		if m.Observer != nil {
			t.provider = m.Observer.Provider
			t.model = m.Observer.Model
		} else if m.Provider != "" && !t.isDecisionModelLegacy(m.Provider, m.Model) {
			t.provider = m.Provider
			t.model = m.Model
		}
		if m.Relevance != nil {
			t.relProvider = m.Relevance.Provider
			t.relModel = m.Relevance.Model
		} else if m.Provider != "" && t.isDecisionModelLegacy(m.Provider, m.Model) {
			t.relProvider = m.Provider
			t.relModel = m.Model
		}
		t.gate = m.GateValue()
		t.threshold = m.ThresholdValue()
		t.budget = m.BudgetValue()
		t.maxResults = m.MaxResultsValue()
		t.consolidate = m.ConsolidateValue()
	}
	t.loadStats()
}

func (t *memoryTab) loadStats() {
	t.entries = 0
	t.lastEntry = ""
	if t.settings.deps.Memory != nil {
		store := t.settings.deps.Memory.Store()
		if store != nil {
			count, lastDate, lastFile := store.Stats()
			t.entries = count
			if lastFile != "" {
				t.lastEntry = lastDate + " · " + lastFile
			}
		}
	}
}

func (t *memoryTab) decisionAvailable() bool {
	if t.settings.deps.Decision == nil {
		return false
	}
	if t.relProvider != "" && t.settings.deps.Decision.HasProvider(t.relProvider) {
		return true
	}
	return len(t.settings.deps.Decision.Models()) > 0
}

func (t *memoryTab) isDecisionModelLegacy(provider, model string) bool {
	if decision.IsDecisionModel(model, "") {
		return true
	}
	return model == "" && provider != "" && t.settings.deps.Decision != nil && t.settings.deps.Decision.HasProvider(provider)
}

func (t *memoryTab) gateUsesThreshold() bool {
	if t.gate == config.GateDecision {
		return true
	}
	return t.gate == config.GateAuto && t.decisionAvailable()
}

func (t *memoryTab) HandleKey(ev *tcell.EventKey) bool {
	t.loadIfNeeded()

	switch ev.Key() {
	case tcell.KeyUp:
		if t.focus > memoryFocusEnabled {
			t.focus--
		} else {
			return false
		}
		return true
	case tcell.KeyDown:
		if t.focus < memoryFocusClear {
			t.focus++
		} else {
			return false
		}
		return true
	case tcell.KeyLeft:
		switch t.focus {
		case memoryFocusEnabled:
			t.enabled = !t.enabled
		case memoryFocusThreshold:
			if t.gateUsesThreshold() {
				t.adjustThreshold(-0.05)
			}
		case memoryFocusBudget:
			t.adjustBudget(-500)
		case memoryFocusMaxResults:
			t.adjustMaxResults(-1)
		case memoryFocusConsolidate:
			t.consolidate = !t.consolidate
		case memoryFocusEntries, memoryFocusLastEntry:
			return true
		default:
			return false
		}
		t.save()
		return true
	case tcell.KeyRight:
		switch t.focus {
		case memoryFocusEnabled:
			t.enabled = !t.enabled
		case memoryFocusThreshold:
			if t.gateUsesThreshold() {
				t.adjustThreshold(0.05)
			}
		case memoryFocusBudget:
			t.adjustBudget(500)
		case memoryFocusMaxResults:
			t.adjustMaxResults(1)
		case memoryFocusConsolidate:
			t.consolidate = !t.consolidate
		case memoryFocusEntries, memoryFocusLastEntry:
			return true
		default:
			return false
		}
		t.save()
		return true
	case tcell.KeyEnter:
		switch t.focus {
		case memoryFocusEnabled:
			t.enabled = !t.enabled
			t.save()
		case memoryFocusObserver:
			t.openObserverModels()
		case memoryFocusRelevance:
			t.openRelevanceModels()
		case memoryFocusConsolidate:
			t.consolidate = !t.consolidate
			t.save()
		case memoryFocusClear:
			t.openClearConfirm()
		}
		return true
	case tcell.KeyRune:
		switch ev.Rune() {
		case 'h':
			if t.focus == memoryFocusThreshold && t.gateUsesThreshold() {
				t.adjustThreshold(-0.05)
				t.save()
			}
			return true
		case 'l':
			if t.focus == memoryFocusThreshold && t.gateUsesThreshold() {
				t.adjustThreshold(0.05)
				t.save()
			}
			return true
		}
	}
	return false
}

func (t *memoryTab) HandleMouse(x, y int, bounds layout.Region, buttons tcell.ButtonMask) bool {
	t.loadIfNeeded()
	row := y - bounds.Top
	wheel := buttons&(tcell.WheelUp|tcell.WheelDown) != 0
	up := buttons&tcell.WheelUp != 0

	adjust := func(f memoryFocus) bool {
		switch f {
		case memoryFocusEnabled:
			t.enabled = !t.enabled
		case memoryFocusThreshold:
			if !t.gateUsesThreshold() {
				return false
			}
			if up {
				t.adjustThreshold(-0.05)
			} else {
				t.adjustThreshold(0.05)
			}
		case memoryFocusBudget:
			if up {
				t.adjustBudget(-500)
			} else {
				t.adjustBudget(500)
			}
		case memoryFocusMaxResults:
			if up {
				t.adjustMaxResults(-1)
			} else {
				t.adjustMaxResults(1)
			}
		case memoryFocusConsolidate:
			t.consolidate = !t.consolidate
		default:
			return false
		}
		t.save()
		return true
	}

	if row >= 0 && row < 7 {
		f := memoryFocus(row)
		t.focus = f
		if wheel {
			adjust(f)
			return true
		}
		if buttons&tcell.ButtonPrimary != 0 {
			switch f {
			case memoryFocusObserver:
				t.openObserverModels()
				return true
			case memoryFocusRelevance:
				t.openRelevanceModels()
				return true
			}
			adjust(f)
		}
		return true
	}
	switch row {
	case 9:
		t.focus = memoryFocusEntries
		return true
	case 10:
		t.focus = memoryFocusLastEntry
		return true
	case 11:
		t.focus = memoryFocusClear
		if buttons&tcell.ButtonPrimary != 0 {
			t.openClearConfirm()
		}
		return true
	}
	return false
}

func (t *memoryTab) Draw(screen tcell.Screen, bounds layout.Region, focused bool) {
	t.loadIfNeeded()
	th := styles.Current()

	rows := []struct {
		label string
		value string
	}{
		{i18n.T("settings.memory.enabled"), t.boolLabel(t.enabled)},
		{i18n.T("settings.memory.observer"), t.observerDisplay()},
		{i18n.T("settings.memory.relevanceModel"), t.relevanceDisplay()},
		{i18n.T("settings.memory.threshold"), t.thresholdDisplay()},
		{i18n.T("settings.memory.budget"), i18n.Tf("settings.memory.chars", t.budget)},
		{i18n.T("settings.memory.maxResults"), fmt.Sprintf("%d", t.maxResults)},
		{i18n.T("settings.memory.consolidate"), t.boolLabel(t.consolidate)},
	}
	for i, r := range rows {
		y := bounds.Top + i
		f := memoryFocus(i)
		style := th.Base().Background(th.InputBg)
		marker := "  "
		if f == t.focus {
			style = th.Base().Foreground(th.InputText).Background(th.Selection)
			marker = "> "
		} else if f == memoryFocusThreshold && !t.gateUsesThreshold() {
			style = th.Base().Foreground(th.Placeholder).Background(th.InputBg)
		}
		label := r.label
		if f == memoryFocusThreshold && !t.gateUsesThreshold() {
			label += " " + i18n.T("common.decisionOnly")
		}
		components.DrawText(screen, bounds.Left+1, y, marker+label, style)
		if r.value != "" {
			components.DrawText(screen, bounds.Right()-len(r.value)-3, y, r.value, style)
		}
	}

	sepY := bounds.Top + len(rows) + 1
	sepStyle := th.Base().Foreground(th.Muted).Background(th.InputBg)
	components.DrawText(screen, bounds.Left+1, sepY, i18n.T("settings.memory.section"), sepStyle)

	stats := []struct {
		label string
		value string
		focus memoryFocus
	}{
		{i18n.T("settings.memory.entries"), fmt.Sprintf("%d", t.entries), memoryFocusEntries},
		{i18n.T("settings.memory.lastEntry"), t.lastEntry, memoryFocusLastEntry},
	}
	for i, s := range stats {
		y := sepY + 1 + i
		style := th.Base().Background(th.InputBg)
		marker := "  "
		if s.focus == t.focus {
			style = th.Base().Foreground(th.InputText).Background(th.Selection)
			marker = "> "
		}
		components.DrawText(screen, bounds.Left+1, y, marker+s.label, style)
		if s.value != "" {
			components.DrawText(screen, bounds.Right()-len(s.value)-3, y, s.value, style)
		}
	}

	clearY := sepY + 3
	clearStyle := th.Base().Background(th.InputBg)
	marker := "  "
	if t.focus == memoryFocusClear {
		clearStyle = th.Base().Foreground(th.InputText).Background(th.Selection)
		marker = "> "
	}
	components.DrawText(screen, bounds.Left+1, clearY, marker+i18n.T("settings.memory.clear"), clearStyle)
}

func (t *memoryTab) boolLabel(v bool) string {
	if v {
		return i18n.T("common.on")
	}
	return i18n.T("common.off")
}

func (t *memoryTab) observerDisplay() string {
	if t.provider == "" {
		return i18n.T("settings.memory.default")
	}
	if t.model != "" {
		return t.provider + "/" + t.model
	}
	return i18n.Tf("common.defaultSuffix", t.provider)
}

func (t *memoryTab) relevanceDisplay() string {
	if t.gate == config.GateScore {
		return i18n.T("settings.memory.gate.score")
	}
	if t.gate == config.GateOff {
		return i18n.T("settings.memory.gate.off")
	}
	if t.relProvider == "" {
		return t.gateDisplay()
	}
	if t.relModel != "" {
		return t.relProvider + "/" + t.relModel
	}
	return i18n.Tf("common.defaultSuffix", t.relProvider)
}

func (t *memoryTab) gateDisplay() string {
	switch t.gate {
	case config.GateDecision:
		return i18n.T("settings.memory.gate.decision")
	case config.GateLLM:
		return i18n.T("settings.memory.gate.llm")
	case config.GateScore:
		return i18n.T("settings.memory.gate.score")
	case config.GateOff:
		return i18n.T("settings.memory.gate.off")
	default:
		return i18n.T("settings.memory.gate.auto")
	}
}

func (t *memoryTab) thresholdDisplay() string {
	return fmt.Sprintf("%.2f", t.threshold)
}

func (t *memoryTab) adjustThreshold(delta float64) {
	next := math.Round((t.threshold+delta)*100) / 100
	if next < 0.05 {
		next = 0.05
	}
	if next > 1 {
		next = 1
	}
	t.threshold = next
}

func (t *memoryTab) adjustBudget(delta int) {
	next := t.budget + delta
	if next < 500 {
		next = 500
	}
	if next > 100000 {
		next = 100000
	}
	t.budget = next
}

func (t *memoryTab) adjustMaxResults(delta int) {
	next := t.maxResults + delta
	if next < 1 {
		next = 1
	}
	if next > 10 {
		next = 10
	}
	t.maxResults = next
}

func (t *memoryTab) save() {
	cfg, err := config.Load()
	if err != nil {
		t.settings.errMsg = i18n.Tf("settings.memory.errSave", err.Error())
		return
	}
	mem := cfg.Memory
	if mem == nil {
		mem = config.DefaultConfig().Memory
	}
	mem.Enabled = t.enabled
	if t.provider != "" {
		mem.Observer = &config.ModelRef{Provider: t.provider, Model: t.model}
	} else {
		mem.Observer = nil
	}
	mem.Provider = ""
	mem.Model = ""
	if t.relProvider != "" {
		mem.Relevance = &config.ModelRef{Provider: t.relProvider, Model: t.relModel}
	} else {
		mem.Relevance = nil
	}
	mem.Gate = t.gate
	mem.ContextBudget = t.budget
	mem.MaxResults = t.maxResults
	thr := t.threshold
	mem.Threshold = &thr
	cons := t.consolidate
	mem.Consolidate = &cons
	cfg.Memory = mem
	if err := config.Save(cfg); err != nil {
		t.settings.errMsg = i18n.Tf("settings.memory.errSave", err.Error())
		return
	}
	t.settings.errMsg = ""
	if t.settings.deps.Config != nil {
		t.settings.deps.Config.Memory = mem
	}
	if t.settings.deps.Memory != nil {
		t.settings.deps.Memory.UpdateConfig(mem)
	}
}

func (t *memoryTab) observerModelItems() []components.ListItem {
	var llmItems []components.ListItem
	if t.settings.deps.LLM != nil && t.settings.deps.Config != nil {
		for _, p := range t.settings.deps.Config.Providers {
			models, ok := t.settings.deps.LLM.ModelsNow(p.Provider)
			if !ok {
				continue
			}
			for _, m := range models {
				label := m.ID
				if m.Name != "" {
					label = m.Name
				}
				llmItems = append(llmItems, components.ListItem{
					Label:  label,
					Detail: p.Provider,
					Marked: t.provider == p.Provider && t.model == m.ID,
					Data:   memoryPick{provider: p.Provider, model: m.ID},
				})
			}
		}
	}

	items := []components.ListItem{{
		Label:  i18n.T("settings.memory.defaultOption"),
		Detail: i18n.T("settings.memory.defaultDetail"),
		Marked: t.provider == "",
		Data:   memoryPick{provider: "", model: ""},
	}}
	if len(llmItems) > 0 {
		items = append(items, components.ListItem{Label: i18n.T("common.llmModels"), Disabled: true})
		items = append(items, llmItems...)
	}
	if len(items) == 1 {
		items = append(items, components.ListItem{Label: i18n.T("common.noModels")})
	}
	return items
}

func (t *memoryTab) openObserverModels() {
	l := components.NewList(i18n.T("settings.memory.selectObserver"))
	l.SetSearchable(true)
	l.SetItems(t.observerModelItems())
	l.SetOnSelect(func(_ int, item components.ListItem) {
		if item.Disabled {
			return
		}
		if pick, ok := item.Data.(memoryPick); ok {
			t.provider = pick.provider
			t.model = pick.model
			t.save()
		}
		t.settings.back()
	})
	modal := &listModal{title: i18n.T("settings.memory.observerTitle"), list: l, onBack: t.settings.back}
	t.settings.openSub(modal)
	t.settings.refreshModels(func() {
		if t.settings.isClosed() || t.settings.sub != modal {
			return
		}
		l.SetItems(t.observerModelItems())
		t.settings.redraw()
	})
}

func (t *memoryTab) relevanceModelItems() []components.ListItem {
	items := []components.ListItem{
		{Label: i18n.T("settings.memory.gate"), Disabled: true},
		{
			Label:  i18n.T("settings.memory.gate.score"),
			Marked: t.gate == config.GateScore,
			Data:   memoryPick{gate: config.GateScore},
		},
		{
			Label:  i18n.T("settings.memory.gate.off"),
			Marked: t.gate == config.GateOff,
			Data:   memoryPick{gate: config.GateOff},
		},
	}

	var decisionItems []components.ListItem
	if t.settings.deps.Decision != nil {
		for _, info := range t.settings.deps.Decision.Models() {
			model := info.ID
			marked := t.relProvider == info.Provider &&
				(t.relModel == model || (t.relModel == "" && model == t.settings.deps.Decision.DefaultModel(info.Provider)))
			decisionItems = append(decisionItems, components.ListItem{
				Label:  model,
				Detail: i18n.Tf("common.decisionDetail", info.Provider),
				Marked: marked,
				Data:   memoryPick{provider: info.Provider, model: model, gate: config.GateDecision},
			})
		}
	}
	if t.relProvider != "" && t.relModel != "" && (t.gate == config.GateDecision || decision.IsDecisionModel(t.relModel, "")) {
		found := false
		for _, item := range decisionItems {
			if pick, ok := item.Data.(memoryPick); ok && pick.provider == t.relProvider && pick.model == t.relModel {
				found = true
				break
			}
		}
		if !found {
			decisionItems = append(decisionItems, components.ListItem{
				Label:  t.relModel,
				Detail: i18n.Tf("common.decisionDetail", t.relProvider),
				Marked: t.gate == config.GateDecision,
				Data:   memoryPick{provider: t.relProvider, model: t.relModel, gate: config.GateDecision},
			})
		}
	}
	if len(decisionItems) > 0 {
		items = append(items, components.ListItem{Label: i18n.T("common.decisions"), Disabled: true})
		items = append(items, decisionItems...)
	}

	var llmItems []components.ListItem
	if t.settings.deps.LLM != nil && t.settings.deps.Config != nil {
		for _, p := range t.settings.deps.Config.Providers {
			models, ok := t.settings.deps.LLM.ModelsNow(p.Provider)
			if !ok {
				continue
			}
			for _, m := range models {
				label := m.ID
				if m.Name != "" {
					label = m.Name
				}
				marked := t.gate == config.GateLLM && t.relProvider == p.Provider && t.relModel == m.ID
				llmItems = append(llmItems, components.ListItem{
					Label:  label,
					Detail: p.Provider,
					Marked: marked,
					Data:   memoryPick{provider: p.Provider, model: m.ID, gate: config.GateLLM},
				})
			}
		}
	}
	if t.gate == config.GateLLM && t.relProvider != "" && t.relModel != "" {
		found := false
		for _, item := range llmItems {
			if pick, ok := item.Data.(memoryPick); ok && pick.provider == t.relProvider && pick.model == t.relModel {
				found = true
				break
			}
		}
		if !found {
			llmItems = append(llmItems, components.ListItem{
				Label:  t.relModel,
				Detail: t.relProvider,
				Marked: true,
				Data:   memoryPick{provider: t.relProvider, model: t.relModel, gate: config.GateLLM},
			})
		}
	}
	if len(llmItems) > 0 {
		items = append(items, components.ListItem{Label: i18n.T("common.llmModels"), Disabled: true})
		items = append(items, llmItems...)
	}
	return items
}

func (t *memoryTab) applyRelevancePick(pick memoryPick) {
	switch pick.gate {
	case config.GateScore, config.GateOff:
		t.gate = pick.gate
		t.relProvider = ""
		t.relModel = ""
	case config.GateDecision, config.GateLLM:
		t.gate = pick.gate
		t.relProvider = pick.provider
		t.relModel = pick.model
	default:
		return
	}
	t.save()
}

func (t *memoryTab) openRelevanceModels() {
	l := components.NewList(i18n.T("settings.memory.selectRelevance"))
	l.SetSearchable(true)
	l.SetItems(t.relevanceModelItems())
	l.SetOnSelect(func(_ int, item components.ListItem) {
		if item.Disabled {
			return
		}
		if pick, ok := item.Data.(memoryPick); ok {
			t.applyRelevancePick(pick)
		}
		t.settings.back()
	})
	modal := &listModal{title: i18n.T("settings.memory.relevanceTitle"), list: l, onBack: t.settings.back}
	t.settings.openSub(modal)
	t.settings.refreshModels(func() {
		if t.settings.isClosed() || t.settings.sub != modal {
			return
		}
		l.SetItems(t.relevanceModelItems())
		t.settings.redraw()
	})
}

func (t *memoryTab) openClearConfirm() {
	l := components.NewList(i18n.T("settings.memory.clear"))
	l.SetItems([]components.ListItem{
		{Label: i18n.T("settings.memory.clearLabel"), Detail: i18n.T("settings.memory.clearDetail")},
		{Label: i18n.T("settings.memory.cancel"), Detail: i18n.T("settings.memory.cancelDetail")},
	})
	l.SetOnSelect(func(i int, _ components.ListItem) {
		if i == 0 {
			t.clearMemory()
		} else {
			t.settings.back()
		}
	})
	t.settings.openSub(&listModal{title: i18n.T("settings.memory.confirmClear"), list: l, onBack: t.settings.back})
}

func (t *memoryTab) clearMemory() {
	if t.settings.deps.Memory == nil {
		t.settings.errMsg = i18n.T("settings.memory.errStoreUnavailable")
		t.settings.back()
		return
	}
	store := t.settings.deps.Memory.Store()
	if store == nil {
		t.settings.errMsg = i18n.T("settings.memory.errStoreUnavailable")
		t.settings.back()
		return
	}
	if err := store.Clear(); err != nil {
		t.settings.errMsg = i18n.Tf("settings.memory.errClear", err.Error())
	} else {
		t.settings.errMsg = ""
		t.loadStats()
	}
	t.settings.back()
}
