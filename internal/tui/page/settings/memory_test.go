package settings

import (
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/peggco/pegg/internal/core/config"
)

func TestMemoryTabFocusReachesStatsAndClear(t *testing.T) {
	s := New(Deps{})
	m := s.memory
	if m.focus != memoryFocusEnabled {
		t.Fatalf("initial focus = %v, want Enabled", m.focus)
	}
	for i := 0; i < 9; i++ {
		if !m.HandleKey(tcell.NewEventKey(tcell.KeyDown, 0, 0)) {
			t.Fatalf("Down not handled at step %d", i)
		}
	}
	if m.focus != memoryFocusClear {
		t.Fatalf("focus = %v, want Clear", m.focus)
	}
	for i := 0; i < 9; i++ {
		if !m.HandleKey(tcell.NewEventKey(tcell.KeyUp, 0, 0)) {
			t.Fatalf("Up not handled at step %d", i)
		}
	}
	if m.focus != memoryFocusEnabled {
		t.Fatalf("focus = %v, want Enabled", m.focus)
	}
}

func TestMemoryTabStatsRowsReadOnly(t *testing.T) {
	s := New(Deps{})
	m := s.memory
	for i := 0; i < 7; i++ {
		m.HandleKey(tcell.NewEventKey(tcell.KeyDown, 0, 0))
	}
	if m.focus != memoryFocusEntries {
		t.Fatalf("focus = %v, want Entries", m.focus)
	}
	if !m.HandleKey(tcell.NewEventKey(tcell.KeyLeft, 0, 0)) {
		t.Fatal("Left should be consumed on read-only row")
	}
	if !m.HandleKey(tcell.NewEventKey(tcell.KeyRight, 0, 0)) {
		t.Fatal("Right should be consumed on read-only row")
	}
	if !m.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0)) {
		t.Fatal("Enter should be consumed on read-only row")
	}
	if m.focus != memoryFocusEntries {
		t.Fatalf("focus changed on read-only row: %v", m.focus)
	}
	m.HandleKey(tcell.NewEventKey(tcell.KeyDown, 0, 0))
	if m.focus != memoryFocusLastEntry {
		t.Fatalf("focus = %v, want LastEntry", m.focus)
	}
	if !m.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, 0)) {
		t.Fatal("Enter should be consumed on read-only row")
	}
	if m.focus != memoryFocusLastEntry {
		t.Fatalf("focus changed on read-only row: %v", m.focus)
	}
}

func TestMemoryTabSavePreservesSkipTools(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := config.DefaultConfig()
	cfg.Memory.SkipTools = []string{"websearch"}
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}

	s := New(Deps{Config: cfg})
	m := s.memory
	m.loadIfNeeded()
	m.applyRelevancePick(memoryPick{gate: config.GateScore})

	got, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Memory.Gate != config.GateScore {
		t.Fatalf("gate = %q, want score", got.Memory.Gate)
	}
	if got.Memory.Relevance != nil {
		t.Fatalf("relevance should be cleared for score gate: %+v", got.Memory.Relevance)
	}
	if len(got.Memory.SkipTools) != 1 || got.Memory.SkipTools[0] != "websearch" {
		t.Fatalf("skip_tools lost: %+v", got.Memory)
	}
}

func TestMemoryTabSavePersistsObserverAndRelevance(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	thr := 0.7
	cons := false
	cfg := config.DefaultConfig()
	cfg.Memory = &config.MemoryConfig{
		Enabled:       true,
		Observer:      &config.ModelRef{Provider: "obs-prov", Model: "obs-model"},
		Relevance:     &config.ModelRef{Provider: "dec-prov", Model: "dec-model"},
		Gate:          config.GateLLM,
		Threshold:     &thr,
		ContextBudget: 4321,
		MaxResults:    4,
		Consolidate:   &cons,
		SkipTools:     []string{"websearch"},
	}
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}

	s := New(Deps{Config: cfg})
	m := s.memory
	m.loadIfNeeded()
	if m.provider != "obs-prov" || m.model != "obs-model" {
		t.Fatalf("loaded observer = %q/%q", m.provider, m.model)
	}
	if m.relProvider != "dec-prov" || m.relModel != "dec-model" {
		t.Fatalf("loaded relevance = %q/%q", m.relProvider, m.relModel)
	}

	m.save()
	got, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Memory.Observer == nil || got.Memory.Observer.Provider != "obs-prov" || got.Memory.Observer.Model != "obs-model" {
		t.Fatalf("observer lost: %+v", got.Memory.Observer)
	}
	if got.Memory.Relevance == nil || got.Memory.Relevance.Provider != "dec-prov" || got.Memory.Relevance.Model != "dec-model" {
		t.Fatalf("relevance lost: %+v", got.Memory.Relevance)
	}
	if got.Memory.Provider != "" || got.Memory.Model != "" {
		t.Fatalf("legacy provider/model not cleared: %q/%q", got.Memory.Provider, got.Memory.Model)
	}
	if len(got.Memory.SkipTools) != 1 || got.Memory.SkipTools[0] != "websearch" {
		t.Fatalf("skip_tools lost: %+v", got.Memory)
	}
	if got.Memory.ContextBudget != 4321 || got.Memory.MaxResults != 4 || got.Memory.Gate != config.GateLLM {
		t.Fatalf("memory settings lost: %+v", got.Memory)
	}
	if got.Memory.Threshold == nil || *got.Memory.Threshold != thr {
		t.Fatalf("threshold lost: %+v", got.Memory.Threshold)
	}
	if got.Memory.Consolidate == nil || *got.Memory.Consolidate != cons {
		t.Fatalf("consolidate lost: %+v", got.Memory.Consolidate)
	}

	m.relProvider = "dec-prov-2"
	m.relModel = "dec-model-2"
	m.save()
	got, err = config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Memory.Observer == nil || got.Memory.Observer.Provider != "obs-prov" {
		t.Fatalf("setting relevance cleared observer: %+v", got.Memory.Observer)
	}
	if got.Memory.Relevance == nil || got.Memory.Relevance.Provider != "dec-prov-2" {
		t.Fatalf("relevance not saved: %+v", got.Memory.Relevance)
	}

	m.provider = "obs-prov-2"
	m.model = "obs-model-2"
	m.save()
	got, err = config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Memory.Relevance == nil || got.Memory.Relevance.Provider != "dec-prov-2" {
		t.Fatalf("setting observer cleared relevance: %+v", got.Memory.Relevance)
	}
	if got.Memory.Observer == nil || got.Memory.Observer.Provider != "obs-prov-2" {
		t.Fatalf("observer not saved: %+v", got.Memory.Observer)
	}
}

func TestMemoryTabMigratesLegacyObserver(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := config.DefaultConfig()
	cfg.Memory.Provider = "legacy-prov"
	cfg.Memory.Model = "legacy-model"
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}

	s := New(Deps{Config: cfg})
	m := s.memory
	m.loadIfNeeded()
	if m.provider != "legacy-prov" || m.model != "legacy-model" {
		t.Fatalf("legacy observer not loaded: %q/%q", m.provider, m.model)
	}

	m.save()
	got, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Memory.Observer == nil || got.Memory.Observer.Provider != "legacy-prov" || got.Memory.Observer.Model != "legacy-model" {
		t.Fatalf("legacy observer not migrated: %+v", got.Memory.Observer)
	}
	if got.Memory.Provider != "" || got.Memory.Model != "" {
		t.Fatalf("legacy provider/model not cleared: %q/%q", got.Memory.Provider, got.Memory.Model)
	}
}

func TestMemoryRelevancePickerListsDiscoveredDecisions(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := config.DefaultConfig()
	dec := newPermDecision(t,
		permDecisionCandidate("openrouter", "sk-or-test", "typesafe/jev-1.13"),
		permDecisionCandidate("keyless-prov", "", "typesafe/jev-1.14"),
	)

	s := New(Deps{Config: cfg, Decision: dec})
	m := s.memory
	m.loadIfNeeded()
	m.openRelevanceModels()
	modal, ok := s.sub.(*listModal)
	if !ok {
		t.Fatalf("sub = %T, want *listModal", s.sub)
	}
	items := modal.list.Items()
	var labels []string
	for _, it := range items {
		labels = append(labels, it.Label)
	}
	if len(items) != 5 {
		t.Fatalf("expected gating header + score/off + decisions header + keyed decision, got %v", labels)
	}
	if items[0].Label != "Relevance gating" || !items[0].Disabled {
		t.Fatalf("first item = %+v, want Relevance gating header", items[0])
	}
	if items[1].Label != "score (free)" || items[2].Label != "off" {
		t.Fatalf("gating options = %q/%q", items[1].Label, items[2].Label)
	}
	if items[3].Label != "Decisions" {
		t.Fatalf("header = %q, want Decisions", items[3].Label)
	}
	if items[4].Label != "typesafe/jev-1.13" || items[4].Detail != "openrouter · decision" {
		t.Fatalf("decision item = %+v", items[4])
	}
	if items[4].Marked {
		t.Fatalf("unconfigured relevance decision must not be marked: %+v", items[4])
	}
}

func TestMemoryRelevancePickerMarksDefaultWhenModelEmpty(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := config.DefaultConfig()
	cfg.Memory.Relevance = &config.ModelRef{Provider: "openrouter"}
	dec := newPermDecision(t,
		permDecisionCandidate("openrouter", "sk-or-test", "vendor/other"),
		permDecisionCandidate("openrouter", "sk-or-test", "typesafe/jev-1.13"),
	)

	s := New(Deps{Config: cfg, Decision: dec})
	m := s.memory
	m.loadIfNeeded()
	if m.relProvider != "openrouter" || m.relModel != "" {
		t.Fatalf("loaded relevance = %q/%q", m.relProvider, m.relModel)
	}
	m.openRelevanceModels()
	modal, ok := s.sub.(*listModal)
	if !ok {
		t.Fatalf("sub = %T, want *listModal", s.sub)
	}
	marked := map[string]bool{}
	for _, it := range modal.list.Items() {
		if it.Disabled {
			continue
		}
		if pick, ok := it.Data.(memoryPick); ok && pick.provider == "openrouter" {
			marked[pick.model] = it.Marked
		}
	}
	if !marked["typesafe/jev-1.13"] {
		t.Fatalf("default relevance model must be marked: %+v", marked)
	}
	if marked["vendor/other"] {
		t.Fatalf("non-default relevance model must not be marked: %+v", marked)
	}
}

func TestMemoryRelevancePickerListsLLMAndAppliesGateSelection(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := config.DefaultConfig()
	cfg.Providers = []config.LLMConfig{{Provider: "llm-prov", APIKey: "sk-llm"}}
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
	mgr := newPermLLM(t, "llm-prov", "chat-model")
	dec := newPermDecision(t, permDecisionCandidate("openrouter", "sk-or-test", "typesafe/jev-1.13"))

	s := New(Deps{Config: cfg, LLM: mgr, Decision: dec})
	m := s.memory
	m.loadIfNeeded()

	items := m.relevanceModelItems()
	gotLabels := make([]string, 0, len(items))
	for _, it := range items {
		gotLabels = append(gotLabels, it.Label)
	}
	wantLabels := []string{
		"Relevance gating", "score (free)", "off",
		"Decisions", "typesafe/jev-1.13",
		"LLM models", "chat-model",
	}
	if len(gotLabels) != len(wantLabels) {
		t.Fatalf("labels = %v, want %v", gotLabels, wantLabels)
	}
	for i := range wantLabels {
		if gotLabels[i] != wantLabels[i] {
			t.Fatalf("label[%d] = %q, want %q (all: %v)", i, gotLabels[i], wantLabels[i], gotLabels)
		}
	}

	check := func(gate string, rel *config.ModelRef) {
		t.Helper()
		got, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		if got.Memory.Gate != gate {
			t.Fatalf("gate = %q, want %q", got.Memory.Gate, gate)
		}
		if rel == nil {
			if got.Memory.Relevance != nil {
				t.Fatalf("relevance = %+v, want nil", got.Memory.Relevance)
			}
			return
		}
		if got.Memory.Relevance == nil || got.Memory.Relevance.Provider != rel.Provider || got.Memory.Relevance.Model != rel.Model {
			t.Fatalf("relevance = %+v, want %+v", got.Memory.Relevance, rel)
		}
	}

	m.applyRelevancePick(memoryPick{gate: config.GateScore})
	check(config.GateScore, nil)

	m.applyRelevancePick(memoryPick{
		provider: "openrouter",
		model:    "typesafe/jev-1.13",
		gate:     config.GateDecision,
	})
	check(config.GateDecision, &config.ModelRef{Provider: "openrouter", Model: "typesafe/jev-1.13"})

	m.applyRelevancePick(memoryPick{
		provider: "llm-prov",
		model:    "chat-model",
		gate:     config.GateLLM,
	})
	check(config.GateLLM, &config.ModelRef{Provider: "llm-prov", Model: "chat-model"})

	m.applyRelevancePick(memoryPick{gate: config.GateOff})
	check(config.GateOff, nil)
}

func TestMemoryLegacyDecisionSplit(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cfg := config.DefaultConfig()
	cfg.Memory.Provider = "openrouter"
	cfg.Memory.Model = "typesafe/jev-1.13"
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}
	dec := newPermDecision(t, permDecisionCandidate("openrouter", "sk-or-test", "typesafe/jev-1.13"))

	s := New(Deps{Config: cfg, Decision: dec})
	m := s.memory
	m.loadIfNeeded()
	if m.provider != "" || m.model != "" {
		t.Fatalf("legacy decision model loaded as observer: %q/%q", m.provider, m.model)
	}
	if m.relProvider != "openrouter" || m.relModel != "typesafe/jev-1.13" {
		t.Fatalf("loaded relevance = %q/%q", m.relProvider, m.relModel)
	}
	m.save()
	got, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Memory.Relevance == nil || got.Memory.Relevance.Provider != "openrouter" || got.Memory.Relevance.Model != "typesafe/jev-1.13" {
		t.Fatalf("relevance not migrated: %+v", got.Memory.Relevance)
	}
	if got.Memory.Provider != "" || got.Memory.Model != "" {
		t.Fatalf("legacy provider/model not cleared: %q/%q", got.Memory.Provider, got.Memory.Model)
	}
}

func TestMemoryLegacyEmptyModelUsesManagerProviderAvailability(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dec := newPermDecision(t, permDecisionCandidate("openrouter", "sk-or-test", "typesafe/jev-1.13"))

	cfg := config.DefaultConfig()
	cfg.Memory.Provider = "openrouter"
	cfg.Memory.Model = ""
	s := New(Deps{Config: cfg, Decision: dec})
	m := s.memory
	m.loadIfNeeded()
	if m.provider != "" || m.relProvider != "openrouter" || m.relModel != "" {
		t.Fatalf("decision provider with empty model = observer %q/%q relevance %q/%q", m.provider, m.model, m.relProvider, m.relModel)
	}

	cfg2 := config.DefaultConfig()
	cfg2.Memory.Provider = "legacy-prov"
	cfg2.Memory.Model = ""
	s2 := New(Deps{Config: cfg2, Decision: dec})
	m2 := s2.memory
	m2.loadIfNeeded()
	if m2.provider != "legacy-prov" || m2.relProvider != "" {
		t.Fatalf("non-decision provider with empty model = observer %q relevance %q", m2.provider, m2.relProvider)
	}
}
