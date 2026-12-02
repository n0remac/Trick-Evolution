package gameui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/n0remac/trick-evolution/domain"
)

func customJoin(t *testing.T, base, room, name, token string, requireExisting bool, want int) testSession {
	t.Helper()
	input, _ := json.Marshal(map[string]any{"room": room, "name": name, "token": token, "custom": true, "requireExisting": requireExisting})
	response, err := http.Post(base+"/game/join", "application/json", bytes.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != want {
		t.Fatalf("custom join HTTP %d, want %d", response.StatusCode, want)
	}
	if want != http.StatusOK {
		return testSession{}
	}
	var session testSession
	if err := json.NewDecoder(response.Body).Decode(&session); err != nil {
		t.Fatal(err)
	}
	return session
}

func TestCustomPendingDraftSurvivesHostReconnect(t *testing.T) {
	s, web := testServer(t)
	host := customJoin(t, web.URL, "custom-reconnect", "Host", "", false, http.StatusOK)
	guest := customJoin(t, web.URL, "custom-reconnect", "Guest", "", true, http.StatusOK)
	a := dialRoom(t, web.URL, host)
	b := dialRoom(t, web.URL, guest)
	_ = readMessage(t, a, "lobby")
	_ = readMessage(t, b, "lobby")
	cfg := domain.DefaultConfig()
	cfg.Mode, cfg.Cadence, cfg.HandSize, cfg.RevealEvery = domain.ModeCustom, domain.CadenceScheduled, 1, 1
	cfg.InitialRules = []domain.RuleID{domain.RuleGamePoint}
	state, err := domain.NewMatch([]domain.SeatID{host.Seat, guest.Seat}, cfg, s.catalog, identityShuffle{})
	if err != nil {
		t.Fatal(err)
	}
	for state.Phase == domain.PhasePlayingTrick {
		view, err := domain.ProjectForSeat(state, s.catalog, state.Turn)
		if err != nil {
			t.Fatal(err)
		}
		legal, err := domain.LegalCards(view, s.catalog)
		if err != nil || len(legal) == 0 {
			t.Fatalf("legal: %v %v", legal, err)
		}
		state, _, err = domain.Step(state, domain.Action{Kind: domain.ActionPlayCard, Seat: state.Turn, Card: legal[0]}, s.catalog)
		if err != nil {
			t.Fatal(err)
		}
	}
	if state.Phase != domain.PhaseAwaitingChoice || len(state.DraftOptions) == 0 {
		t.Fatalf("draft: %+v", state)
	}
	s.mu.Lock()
	r := s.rooms["custom-reconnect"]
	s.mu.Unlock()
	r.mu.Lock()
	r.config = cfg
	r.state = &state
	r.dealReadyAt = time.Now().Add(10 * time.Second)
	r.mu.Unlock()
	r.publish()
	_ = readMessage(t, a, "state")
	_ = readMessage(t, b, "state")
	_ = a.Close()
	rejoined := customJoin(t, web.URL, "custom-reconnect", "Host", host.Token, true, http.StatusOK)
	c := dialRoom(t, web.URL, rejoined)
	pending := readMessage(t, c, "state")
	if pending.View == nil || pending.View.Public.Phase != domain.PhaseAwaitingChoice || pending.View.Public.PendingBoundaryID != state.PendingBoundaryID {
		t.Fatal("host reconnect lost pending draft")
	}
	choice := pending.View.Public.DraftOptions[0]
	sendCommand(t, c, command{Type: "choose_rule", ID: "take-once", Rule: choice, BoundaryID: state.PendingBoundaryID})
	_ = readMessage(t, c, "ack")
	chosen := readMessage(t, c, "state")
	if chosen.View == nil || chosen.View.Public.Phase != domain.PhaseHandComplete {
		t.Fatal("host choice did not close draft")
	}
	sendCommand(t, c, command{Type: "choose_rule", ID: "take-once", Rule: choice, BoundaryID: state.PendingBoundaryID})
	_ = readMessage(t, c, "ack")
	r.mu.Lock()
	fieldLength := len(r.state.Field)
	r.mu.Unlock()
	if fieldLength != len(state.Field)+1 {
		t.Fatalf("duplicate command applied card twice: %d", fieldLength)
	}
}

func TestCustomDraftTimeoutSkipsWhenHostAway(t *testing.T) {
	s, web := testServer(t)
	s.draftTimeout = 20 * time.Millisecond
	host := customJoin(t, web.URL, "custom-timeout", "Host", "", false, http.StatusOK)
	guest := customJoin(t, web.URL, "custom-timeout", "Guest", "", true, http.StatusOK)
	cfg := domain.DefaultConfig()
	cfg.Mode, cfg.Cadence, cfg.HandSize, cfg.RevealEvery = domain.ModeCustom, domain.CadenceScheduled, 1, 1
	state, err := domain.NewMatch([]domain.SeatID{host.Seat, guest.Seat}, cfg, s.catalog, identityShuffle{})
	if err != nil {
		t.Fatal(err)
	}
	for state.Phase == domain.PhasePlayingTrick {
		view, err := domain.ProjectForSeat(state, s.catalog, state.Turn)
		if err != nil {
			t.Fatal(err)
		}
		legal, err := domain.LegalCards(view, s.catalog)
		if err != nil || len(legal) == 0 {
			t.Fatalf("legal: %v %v", legal, err)
		}
		state, _, err = domain.Step(state, domain.Action{Kind: domain.ActionPlayCard, Seat: state.Turn, Card: legal[0]}, s.catalog)
		if err != nil {
			t.Fatal(err)
		}
	}
	if state.Phase != domain.PhaseAwaitingChoice {
		t.Fatal("no draft to time out")
	}
	s.mu.Lock()
	r := s.rooms["custom-timeout"]
	s.mu.Unlock()
	r.mu.Lock()
	r.config, r.state = cfg, &state
	r.mu.Unlock()
	r.scheduleDraftTimeout()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		r.mu.Lock()
		finished := r.state.Phase == domain.PhaseHandComplete
		unchanged := len(r.state.Field) == len(state.Field) && r.state.PendingBoundaryID == ""
		r.mu.Unlock()
		if finished {
			if !unchanged {
				t.Fatal("timeout added a rule")
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("host-away draft did not time out")
}

func TestCustomRoomReconnectAndExpiredLink(t *testing.T) {
	s, web := testServer(t)
	host := customJoin(t, web.URL, "custom-lobby", "Host", "", false, http.StatusOK)
	guest := customJoin(t, web.URL, "custom-lobby", "Guest", "", true, http.StatusOK)
	a, b := dialRoom(t, web.URL, host), dialRoom(t, web.URL, guest)
	first := readMessage(t, a, "lobby")
	second := readMessage(t, b, "lobby")
	if first.Config == nil || first.Config.Mode != domain.ModeCustom || first.Config.Cadence != domain.CadenceFixed || second.Config == nil || !reflect.DeepEqual(second.Config, first.Config) {
		t.Fatalf("custom lobby diverged: %+v / %+v", first.Config, second.Config)
	}
	_ = a.Close()
	rejoined := customJoin(t, web.URL, "custom-lobby", "Host", host.Token, true, http.StatusOK)
	if rejoined.Seat != host.Seat || rejoined.Token != host.Token {
		t.Fatal("reconnect lost host identity")
	}
	c := dialRoom(t, web.URL, rejoined)
	if snapshot := readMessage(t, c, "lobby"); snapshot.Config == nil || snapshot.Config.Mode != domain.ModeCustom {
		t.Fatal("reconnect lost mode")
	}
	customJoin(t, web.URL, "expired-room-link", "Visitor", "", true, http.StatusGone)
	s.mu.Lock()
	_, created := s.rooms["expired-room-link"]
	s.mu.Unlock()
	if created {
		t.Fatal("expired link created an unrelated match")
	}
	s.reconcileEndless()
	s.mu.Lock()
	mode := s.rooms["custom-lobby"].config.Mode
	s.mu.Unlock()
	if mode != domain.ModeCustom {
		t.Fatal("matchmaking changed custom room")
	}
}

func TestCustomHostAdjustsBotSeats(t *testing.T) {
	s, web := testServer(t)
	host := customJoin(t, web.URL, "custom-seats", "Host", "", false, http.StatusOK)
	conn := dialRoom(t, web.URL, host)
	_ = readMessage(t, conn, "lobby")
	for i := 1; i <= 2; i++ {
		sendCommand(t, conn, command{Type: "add_bot", ID: "add-" + string(rune('0'+i))})
		_ = readMessage(t, conn, "ack")
		if lobby := readMessage(t, conn, "lobby"); len(lobby.Seats) != i+1 {
			t.Fatalf("bot seat count: %d", len(lobby.Seats))
		}
	}
	sendCommand(t, conn, command{Type: "remove_bot", ID: "remove-one"})
	_ = readMessage(t, conn, "ack")
	if lobby := readMessage(t, conn, "lobby"); len(lobby.Seats) != 2 || !lobby.Seats[1].Bot {
		t.Fatalf("bot removal: %+v", lobby.Seats)
	}
	sendCommand(t, conn, command{Type: "remove_bot", ID: "remove-one"})
	_ = readMessage(t, conn, "ack")
	s.mu.Lock()
	r := s.rooms["custom-seats"]
	s.mu.Unlock()
	r.mu.Lock()
	count := len(r.seats)
	r.mu.Unlock()
	if count != 2 {
		t.Fatal("duplicate removal changed seats")
	}
}
