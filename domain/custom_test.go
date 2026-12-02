package domain

import (
	"encoding/json"
	"reflect"
	"testing"
)

func customConfig(cadence RuleCadence) Config {
	cfg := DefaultConfig()
	cfg.Mode, cfg.Cadence, cfg.HandSize, cfg.MaxHands, cfg.RevealEvery = ModeCustom, cadence, 2, 4, 1
	return cfg
}

func TestCustomFixedFourSeatPartnershipAndAuction(t *testing.T) {
	cfg := customConfig(CadenceFixed)
	cfg.InitialRules = []RuleID{RulePartnership, RuleAuction}
	catalog := DefaultCatalog()
	state, err := NewMatch([]SeatID{"a", "b", "c", "d"}, cfg, catalog, identityShuffle{})
	if err != nil {
		t.Fatal(err)
	}
	if state.Phase != PhaseAuction || state.DealSize != 2 || len(state.HandTeams) != 4 {
		t.Fatalf("first hand: phase %s, deal %d, teams %v", state.Phase, state.DealSize, state.HandTeams)
	}
	initial := append([]RuleInstance(nil), state.Field...)
	for i := 0; i < 2; i++ {
		state = finishHand(t, state)
		if state.Phase != PhaseHandComplete || state.CompletedHands != i+1 || len(state.DraftOptions) != 0 || !reflect.DeepEqual(state.Field, initial) {
			t.Fatalf("fixed boundary %d changed rules: %+v", i+1, state)
		}
		state = handAction(t, state, Action{Kind: ActionStartHand, Seat: "a", DeckOrder: canonicalOrder()})
		if state.Phase != PhaseAuction || state.DealSize != 2 {
			t.Fatalf("next deal: %s %d", state.Phase, state.DealSize)
		}
	}
}

func TestCustomScheduledBoundarySkipChoiceAndSnapshot(t *testing.T) {
	cfg := customConfig(CadenceScheduled)
	cfg.RevealEvery = 2
	cfg.InitialRules = []RuleID{RuleGamePoint}
	catalog := DefaultCatalog()
	state, err := NewMatch([]SeatID{"a", "b"}, cfg, catalog, identityShuffle{})
	if err != nil {
		t.Fatal(err)
	}
	state = finishHand(t, state)
	if state.Phase != PhaseHandComplete || state.CompletedHands != 1 {
		t.Fatalf("draft before first due boundary: %+v", state)
	}
	state = handAction(t, state, Action{Kind: ActionStartHand, Seat: "a", DeckOrder: canonicalOrder()})
	state = finishHand(t, state)
	if state.Phase != PhaseAwaitingChoice || state.CompletedHands != 2 || state.PendingBoundaryID == "" || len(state.DraftOptions) == 0 {
		t.Fatalf("missing first scheduled draft: %+v", state)
	}
	if _, _, err := Step(state, Action{Kind: ActionStartHand, Seat: "a", DeckOrder: canonicalOrder()}, catalog); err == nil {
		t.Fatal("dealt before draft decision")
	}
	if _, _, err := Step(state, Action{Kind: ActionChooseRule, Seat: "b", BoundaryID: state.PendingBoundaryID}, catalog); err == nil {
		t.Fatal("guest chose draft")
	}
	encoded, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	var restored MatchState
	if err := json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(restored.Config, cfg) || restored.PendingBoundaryID != state.PendingBoundaryID || !reflect.DeepEqual(restored.DraftOptions, state.DraftOptions) {
		t.Fatal("snapshot lost custom cadence or pending choice")
	}
	boundary := state.PendingBoundaryID
	state = handAction(t, state, Action{Kind: ActionChooseRule, Seat: "a", BoundaryID: boundary})
	if _, _, err := Step(state, Action{Kind: ActionChooseRule, Seat: "a", BoundaryID: boundary}, catalog); err == nil {
		t.Fatal("duplicate skip accepted")
	}
	state = handAction(t, state, Action{Kind: ActionStartHand, Seat: "a", DeckOrder: canonicalOrder()})
	state = finishHand(t, state)
	state = handAction(t, state, Action{Kind: ActionStartHand, Seat: "a", DeckOrder: canonicalOrder()})
	state = finishHand(t, state)
	if state.Phase != PhaseGameComplete || state.CompletedHands != 4 {
		t.Fatalf("finite result: %+v", state)
	}
}

func TestCustomScheduledAdditionStartsNextAuction(t *testing.T) {
	cfg := customConfig(CadenceScheduled)
	cfg.InitialRules = []RuleID{RuleGamePoint}
	catalog := DefaultCatalog()
	state, err := NewMatch([]SeatID{"a", "b"}, cfg, catalog, identityShuffle{})
	if err != nil {
		t.Fatal(err)
	}
	state = finishHand(t, state)
	if state.Phase != PhaseAwaitingChoice {
		t.Fatalf("boundary: %s", state.Phase)
	}
	found := false
	for _, id := range state.DraftOptions {
		found = found || id == RuleAuction
	}
	if !found {
		t.Fatalf("Auction missing from curated custom draft: %v", state.DraftOptions)
	}
	beforeDeal := state.DealSize
	state = handAction(t, state, Action{Kind: ActionChooseRule, Seat: "a", Rule: RuleAuction, BoundaryID: state.PendingBoundaryID})
	if state.Phase != PhaseHandComplete || state.DealSize != beforeDeal {
		t.Fatal("addition changed completed hand")
	}
	state = handAction(t, state, Action{Kind: ActionStartHand, Seat: "a", DeckOrder: canonicalOrder()})
	if state.Phase != PhaseAuction {
		t.Fatalf("addition did not affect next auction: %s", state.Phase)
	}
}

func TestCustomInvalidStartingCombinations(t *testing.T) {
	cfg := customConfig(CadenceFixed)
	catalog := DefaultCatalog()
	cfg.InitialRules = []RuleID{RulePartnership}
	if err := ValidateInitialSetup(cfg, 2, catalog); err == nil {
		t.Fatal("partnership accepted with two seats")
	}
	cfg.InitialRules = []RuleID{RuleBidTricks}
	if err := ValidateInitialSetup(cfg, 4, catalog); err == nil {
		t.Fatal("bidding dependent accepted without auction")
	}
	cfg.InitialRules = []RuleID{RuleExpandedHand}
	cfg.HandSize = 12
	if err := ValidateInitialSetup(cfg, 4, catalog); err == nil {
		t.Fatal("oversized effective deal accepted")
	}
}

func TestCustomBiddingAndPartnershipCanStartIndependently(t *testing.T) {
	catalog := DefaultCatalog()
	for _, setup := range []struct {
		seats int
		rules []RuleID
	}{
		{2, []RuleID{RuleAuction}},
		{4, []RuleID{RulePartnership}},
		{4, []RuleID{RulePartnership, RuleAuction}},
	} {
		cfg := customConfig(CadenceFixed)
		cfg.InitialRules = setup.rules
		if err := ValidateInitialSetup(cfg, setup.seats, catalog); err != nil {
			t.Fatalf("%v with %d seats: %v", setup.rules, setup.seats, err)
		}
	}
}

func TestCustomUnavailableDraftAdvances(t *testing.T) {
	cfg := customConfig(CadenceScheduled)
	catalog := DefaultCatalog()
	state, err := NewMatch([]SeatID{"a", "b"}, cfg, catalog, identityShuffle{})
	if err != nil {
		t.Fatal(err)
	}
	state.RuleDraw = nil
	state = finishHand(t, state)
	if state.Phase != PhaseHandComplete || state.CompletedHands != 1 || len(state.DraftOptions) != 0 {
		t.Fatalf("empty graph blocked play: %+v", state)
	}
	state = handAction(t, state, Action{Kind: ActionStartHand, Seat: "a", DeckOrder: canonicalOrder()})
	state = finishHand(t, state)
	if state.Phase != PhaseHandComplete || state.CompletedHands != 2 {
		t.Fatal("unavailable draft did not retry at next boundary")
	}
}
