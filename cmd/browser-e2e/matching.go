package main

import (
	"fmt"
	"time"
)

func (r *runner) matchingSmoke() error {
	guest, err := r.browser.newPage(r.ctx, "bob", r.httpServer.URL+"/game")
	if err != nil {
		return err
	}
	r.bob = guest
	for _, page := range []*page{r.alice, r.bob} {
		name := "Alice"
		if page == r.bob {
			name = "Bob"
		}
		if err := r.waitPage(page, name+" Endless entry", 12*time.Second, func(s uiState) bool { return s.Ready }); err != nil {
			return err
		}
		expression := fmt.Sprintf(`(() => {const f=document.getElementById('endless-form');f.elements.name.value=%q;f.requestSubmit();return true})()`, name)
		if err := page.eval(r.ctx, expression, nil); err != nil {
			return err
		}
		if err := r.waitPage(page, name+" solo run", 15*time.Second, func(s uiState) bool { return s.Hand == 1 && s.Connection == "Connected" && len(s.Scores) == 2 }); err != nil {
			return err
		}
	}
	if err := r.autoplay(0); err != nil {
		return err
	}
	a, _, err := r.waitBoth("compatible Endless room match", 85*time.Second, func(a, b uiState) bool {
		return a.Hand >= 4 && b.Hand >= 4 && hasScore(a, "Alice") && hasScore(a, "Bob") && hasScore(b, "Alice") && hasScore(b, "Bob")
	})
	if err != nil {
		return err
	}
	if err := r.stopAutoplay(); err != nil {
		return err
	}
	var roomA, roomB string
	if err := r.alice.eval(r.ctx, `JSON.parse(sessionStorage.getItem('trick-evolution:endless')).room`, &roomA); err != nil {
		return err
	}
	if err := r.bob.eval(r.ctx, `JSON.parse(sessionStorage.getItem('trick-evolution:endless')).room`, &roomB); err != nil {
		return err
	}
	if roomA == "" || roomA != roomB {
		return fmt.Errorf("matched players retained different rooms: %q %q", roomA, roomB)
	}
	r.result.Final = a
	r.steps = append(r.steps, "Two independent solo Endless runs matched at a compatible round boundary into one room with both players' scores")
	return r.checkConsole()
}

func hasScore(state uiState, name string) bool {
	for _, score := range state.Scores {
		if score.Name == name {
			return true
		}
	}
	return false
}
