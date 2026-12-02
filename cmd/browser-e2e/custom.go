package main

import (
	"fmt"
	"reflect"
	"strings"
	"time"
)

func (r *runner) customSmoke() error {
	if err := r.join(r.alice, "Alice"); err != nil {
		return err
	}
	var link string
	if err := r.alice.eval(r.ctx, `location.href`, &link); err != nil {
		return err
	}
	if !strings.Contains(link, "room=") {
		return fmt.Errorf("custom room link missing code: %s", link)
	}
	guest, err := r.browser.newPage(r.ctx, "bob", link)
	if err != nil {
		return err
	}
	r.bob = guest
	if err := r.join(r.bob, "Bob"); err != nil {
		return err
	}
	if _, _, err := r.waitBoth("custom lobby", 15*time.Second, func(a, b uiState) bool { return a.SeatTiles == 2 && b.SeatTiles == 2 }); err != nil {
		return err
	}
	if err := r.closeReview(r.alice); err != nil {
		return err
	}
	if err := r.closeReview(r.bob); err != nil {
		return err
	}
	for seats := 3; seats <= 4; seats++ {
		if err := r.alice.click(r.ctx, "Add bot"); err != nil {
			return err
		}
		if _, _, err := r.waitBoth("four seat lobby", 12*time.Second, func(a, b uiState) bool { return a.SeatTiles == seats && b.SeatTiles == seats }); err != nil {
			return err
		}
	}
	if err := r.configureCustom(1, false, "phase.partner_across"); err != nil {
		return err
	}
	if err := r.startFromLobby(r.alice); err != nil {
		return err
	}
	a, b, err := r.waitBoth("fixed partnership first hand", 20*time.Second, func(a, b uiState) bool {
		return a.Hand == 1 && b.Hand == 1 && len(a.Scores) == 4 && len(b.Scores) == 4 && a.HandCards == 1 && b.HandCards == 1
	})
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(a.Rules, b.Rules) || !containsString(a.Rules, "Partner Across") {
		return fmt.Errorf("fixed rules differ: %v / %v", a.Rules, b.Rules)
	}
	if err := r.bob.cdp.call(r.ctx, "Page.reload", map[string]any{}, nil); err != nil {
		return err
	}
	_, b, err = r.waitBoth("guest refresh keeps fixed rules", 20*time.Second, func(a, b uiState) bool {
		return a.Hand == 1 && b.Hand == 1 && b.Connection == "Connected" && reflect.DeepEqual(a.Rules, b.Rules)
	})
	if err != nil {
		return err
	}
	if err := r.autoplay(0); err != nil {
		return err
	}
	_, _, err = r.waitBoth("fixed next hand", 25*time.Second, func(a, b uiState) bool {
		return a.Hand == 2 && b.Hand == 2 && reflect.DeepEqual(a.Rules, b.Rules) && containsString(a.Rules, "Partner Across")
	})
	if err != nil {
		return err
	}
	if err := r.stopAutoplay(); err != nil {
		return err
	}
	r.steps = append(r.steps, "Two browsers joined a four-seat fixed partnership room, refreshed, and kept the same rules through the next deal")

	newHost, err := r.browser.newPage(r.ctx, "scheduled-host", r.httpServer.URL+"/game")
	if err != nil {
		return err
	}
	r.alice = newHost
	if err := r.join(r.alice, "Alice"); err != nil {
		return err
	}
	if err := r.alice.eval(r.ctx, `location.href`, &link); err != nil {
		return err
	}
	newGuest, err := r.browser.newPage(r.ctx, "scheduled-guest", link)
	if err != nil {
		return err
	}
	r.bob = newGuest
	if err := r.join(r.bob, "Bob"); err != nil {
		return err
	}
	if _, _, err := r.waitBoth("scheduled lobby", 15*time.Second, func(a, b uiState) bool { return a.SeatTiles == 2 && b.SeatTiles == 2 }); err != nil {
		return err
	}
	if err := r.closeReview(r.alice); err != nil {
		return err
	}
	if err := r.closeReview(r.bob); err != nil {
		return err
	}
	if err := r.configureCustom(1, true, "rule.game_point"); err != nil {
		return err
	}
	if err := r.startFromLobby(r.alice); err != nil {
		return err
	}
	if _, _, err := r.waitBoth("scheduled first hand", 15*time.Second, func(a, b uiState) bool { return a.Hand == 1 && b.Hand == 1 && a.HandCards == 1 && b.HandCards == 1 }); err != nil {
		return err
	}
	if err := r.autoplay(0); err != nil {
		return err
	}
	if _, _, err := r.waitBoth("scheduled host draft", 20*time.Second, func(a, b uiState) bool {
		return strings.Contains(a.TurnIndicator, "Choose a rule") && strings.Contains(b.TurnIndicator, "Choose a rule")
	}); err != nil {
		return err
	}
	if err := r.stopAutoplay(); err != nil {
		return err
	}
	if err := r.alice.clickSelector(r.ctx, `form:has(input[name="rule"][value="rule.competitive_auction"]) button`); err != nil {
		return err
	}
	a, b, err = r.waitBoth("addition applies at next auction", 20*time.Second, func(a, b uiState) bool {
		return a.Hand == 2 && b.Hand == 2 && containsString(a.Rules, "Competitive Auction") && reflect.DeepEqual(a.Rules, b.Rules)
	})
	if err != nil {
		return err
	}
	var auctions bool
	if err := r.alice.eval(r.ctx, `Boolean(document.querySelector('.auction-panel'))`, &auctions); err != nil {
		return err
	}
	if !auctions {
		return fmt.Errorf("chosen auction did not start before second hand")
	}
	r.result.Final = a
	r.steps = append(r.steps, "Two browsers saw a scheduled draft after one completed hand; the host choice entered the next deal and auction")
	return r.checkConsole()
}

func (r *runner) configureCustom(handSize int, scheduled bool, rule string) error {
	if err := r.alice.clickSelector(r.ctx, `#rules-open`); err != nil {
		return err
	}
	expression := fmt.Sprintf(`(() => {const f=document.getElementById('review-settings-form');f.querySelector('[data-setting="hand-size"]').value=%q;f.querySelector('[data-setting="reveal-every"]').value='1';f.querySelector('[name="cadence"][value="%s"]').checked=true;f.querySelector('[data-initial-rule="%s"]').checked=true;return true})()`, fmt.Sprint(handSize), map[bool]string{true: "scheduled", false: "fixed"}[scheduled], rule)
	if err := r.alice.eval(r.ctx, expression, nil); err != nil {
		return err
	}
	if err := r.alice.clickSelector(r.ctx, `#review-settings-form button[type="submit"]`); err != nil {
		return err
	}
	if err := r.waitPage(r.alice, "custom settings saved", 12*time.Second, func(s uiState) bool { return strings.Contains(s.SettingsFeedback, "Settings saved") }); err != nil {
		return err
	}
	return r.closeReview(r.alice)
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
