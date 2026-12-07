// Chat and notification screens.
package tui

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"mangahub/internal/udp"
	ws "mangahub/internal/websocket"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type chatView struct {
	room, input *tview.InputField
	log         *tview.TextView
}

type noticesView struct {
	text  *tview.TextView
	items []string
}

// ---- Discussion ----

func (a *App) buildChat() tview.Primitive {
	v := &a.chat
	v.room = tview.NewInputField().SetLabel(" Room (Enter to join): ").SetText("general")
	v.log = tview.NewTextView().SetDynamicColors(true).SetWordWrap(true).SetMaxLines(500)
	v.log.SetBorder(true).SetTitle(" Discussion ")
	// Redraw is already handled by update(); scroll to the newest line.
	v.log.ScrollToEnd()
	v.input = tview.NewInputField().SetLabel(" Message: ").
		SetAcceptanceFunc(tview.InputFieldMaxLength(500))
	v.room.SetDoneFunc(func(key tcell.Key) {
		switch key {
		case tcell.KeyEnter:
			a.joinRoom()
		case tcell.KeyTab:
			a.ui.SetFocus(v.input)
		}
	})
	v.input.SetDoneFunc(func(key tcell.Key) {
		switch key {
		case tcell.KeyEnter:
			a.sendChat()
		case tcell.KeyTab, tcell.KeyBacktab:
			a.ui.SetFocus(v.room)
		}
	})
	return tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(v.room, 1, 0, true).
		AddItem(v.log, 0, 1, false).
		AddItem(v.input, 1, 0, false)
}

func websocketURL(api string) (string, error) {
	u, err := url.Parse(api)
	if err != nil {
		return "", err
	}
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "ws"
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/ws"
	return u.String(), nil
}

// joinRoom reuses the connection, or dials one first.
func (a *App) joinRoom() {
	s := a.s
	if s == nil {
		return
	}
	room := strings.ToLower(strings.TrimSpace(a.chat.room.GetText()))
	if !ws.ValidRoom(room) {
		a.fail("Room names use a-z, 0-9, '-' and '_' (max 64).")
		return
	}
	s.wantRoom = room
	if s.chat != nil {
		client := s.chat
		go func() {
			if err := client.Join(room); err != nil {
				a.updateFor(s, func() { a.fail("Join failed: " + err.Error()) })
			}
		}()
		return
	}
	if s.chatState == "connecting" {
		return
	}
	s.chatState = "connecting"
	s.chatGen++
	gen := s.chatGen
	a.refreshHeader()
	target, err := websocketURL(a.cfg.APIURL)
	if err != nil {
		a.fail(err.Error())
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(s.ctx, requestLimit)
		defer cancel()
		client, err := ws.Dial(ctx, target, s.token,
			func(m ws.Message) { a.updateFor(s, func() { a.onChat(m) }) },
			func(error) {
				a.updateFor(s, func() {
					if s.chatGen != gen {
						return
					}
					s.chat, s.room, s.chatState = nil, "", "disconnected"
					a.refreshHeader()
					a.chatLine("[red]Connection lost. Press Enter on the room name to rejoin.[-]")
				})
			})
		stale := false
		var wanted string
		a.update(func() {
			if a.s != s {
				stale = true
				return
			}
			if err != nil {
				s.chatState = "disconnected"
				a.fail(err.Error())
			} else {
				s.chat, s.chatState = client, "connected"
				wanted = s.wantRoom
			}
			a.refreshHeader()
		})
		switch {
		case err != nil:
		case stale:
			client.Close()
		default:
			_ = client.Join(wanted)
		}
	}()
}

func (a *App) sendChat() {
	s := a.s
	text := strings.TrimSpace(a.chat.input.GetText())
	if s == nil || text == "" {
		return
	}
	if s.chat == nil || s.room == "" {
		a.fail("Join a room first.")
		return
	}
	client, room := s.chat, s.room
	a.chat.input.SetText("")
	go func() {
		if err := client.Send(room, text); err != nil {
			a.updateFor(s, func() { a.fail("Send failed: " + err.Error()) })
		}
	}()
}

func (a *App) chatLine(line string) {
	fmt.Fprintln(a.chat.log, line)
	a.chat.log.ScrollToEnd()
}

func localTime(stamp string) string {
	t, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return ""
	}
	return t.Local().Format("15:04")
}

func (a *App) onChat(m ws.Message) {
	switch m.Type {
	case ws.TypeJoined:
		if a.s.room != m.Room {
			a.chat.log.Clear()
		}
		a.s.room = m.Room
		a.s.chatState = "in " + m.Room
		a.chat.log.SetTitle(" Discussion: " + tview.Escape(m.Room) + " ")
		a.refreshHeader()
		if a.current == pageChat {
			a.ui.SetFocus(a.chat.input)
		}
	case ws.TypeMessage:
		if m.Room == a.s.room {
			a.chatLine(fmt.Sprintf("%s [::b]%s[::-]: %s", localTime(m.SentAt), tview.Escape(m.Username), tview.Escape(m.Text)))
		}
	case ws.TypeSystem:
		if m.Room == a.s.room {
			a.chatLine(fmt.Sprintf("%s [gray]%s[-]", localTime(m.SentAt), tview.Escape(m.Text)))
		}
	case ws.TypeError:
		a.fail("Chat: " + m.Error)
	}
}

// ---- Notifications ----

func (a *App) buildNotices() tview.Primitive {
	t := tview.NewTextView().SetDynamicColors(true).SetWordWrap(true)
	t.SetBorder(true).SetTitle(" Notifications (s: subscribe, u: unsubscribe) ")
	t.SetInputCapture(func(ev *tcell.EventKey) *tcell.EventKey {
		if ev.Key() != tcell.KeyRune || a.s == nil || a.s.udp == nil {
			return ev
		}
		client := a.s.udp
		switch ev.Rune() {
		case 's':
			go func() { _ = client.Subscribe() }()
		case 'u':
			go func() { _ = client.Unsubscribe() }()
		default:
			return ev
		}
		return nil
	})
	a.notices.text = t
	a.renderNotices()
	return t
}

func (a *App) renderNotices() {
	state := udp.StateOff
	if a.s != nil {
		state = a.s.udpState
	}
	body := "No chapter alerts yet."
	if len(a.notices.items) > 0 {
		body = strings.Join(a.notices.items, "\n")
	}
	a.notices.text.SetText("Subscription: " + tview.Escape(state) +
		"\nAlerts use UDP: delivery is best-effort.\n\n" + body)
}

func (a *App) addNotice(m udp.Message) {
	line := fmt.Sprintf("%s  [yellow]New chapter[-]: %s now has %d chapters",
		localTime(m.ReleasedAt), tview.Escape(m.Title), m.TotalChapters)
	a.notices.items = append([]string{line}, a.notices.items...)
	if len(a.notices.items) > 100 {
		a.notices.items = a.notices.items[:100]
	}
	a.renderNotices()
	if cached, ok := a.catalog[m.MangaID]; ok {
		cached.TotalChapters = m.TotalChapters
		a.catalog[m.MangaID] = cached
		for i, r := range a.results {
			if r.ID == m.MangaID {
				a.results[i].TotalChapters = m.TotalChapters
				a.browser.table.GetCell(i+1, 4).SetText(fmt.Sprint(m.TotalChapters))
			}
		}
		if a.detail.ID == m.MangaID {
			a.renderDetails(cached)
		}
		a.renderLibrary()
	}
	a.success(fmt.Sprintf("New chapter: %s (%d). Press F5 to view.", m.Title, m.TotalChapters))
}
