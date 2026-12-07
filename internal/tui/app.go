// Package tui is the MangaHub terminal interface.
//
// Threading rule: widgets and App fields are touched only on the tview event
// loop. Network work runs in goroutines that return results through update().
// update() must never be called from the event loop itself (it would deadlock).
package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tcpclient "mangahub/internal/tcp/client"
	"mangahub/internal/udp"
	ws "mangahub/internal/websocket"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// Config holds server addresses.
type Config struct {
	APIURL  string // http://127.0.0.1:8080
	TCPAddr string // 127.0.0.1:9090
	UDPAddr string // 127.0.0.1:9091
}

// Page names.
const (
	pageLogin    = "login"
	pageBrowser  = "browser"
	pageDetails  = "details"
	pageLibrary  = "library"
	pageEdit     = "edit"
	pageChat     = "chat"
	pageNotices  = "notices"
	pageHelp     = "help"
	requestLimit = 8 * time.Second
)

var statuses = []string{"plan-to-read", "reading", "completed"}

type session struct {
	username  string
	api       *API
	token     string
	ctx       context.Context
	cancel    context.CancelFunc
	udp       *udp.Client
	chat      *ws.Client
	chatGen   int
	room      string
	wantRoom  string
	tcpState  string
	udpState  string
	chatState string
}

// App is the whole terminal program.
type App struct {
	cfg  Config
	api  *API
	ui   *tview.Application
	root *tview.Pages

	header  *tview.TextView
	message *tview.TextView
	current string
	back    string

	s *session // nil when logged out

	catalog map[string]Manga // titles and chapter limits for the library view
	entries []Entry
	results []Manga
	detail  Manga
	editing Entry

	login   loginView
	browser browserView
	details detailsView
	library libraryView
	chat    chatView
	notices noticesView
	help    *tview.TextView
}

// New builds the interface. Call Run to start it.
func New(cfg Config) *App {
	a := &App{cfg: cfg, api: NewAPI(cfg.APIURL), ui: tview.NewApplication(), catalog: map[string]Manga{}}

	a.header = tview.NewTextView().SetDynamicColors(true)
	a.message = tview.NewTextView().SetDynamicColors(true)
	a.root = tview.NewPages()
	a.help = tview.NewTextView().SetDynamicColors(true)
	a.help.SetBorder(true).SetTitle(" Connection Status / Help ")

	a.root.AddPage(pageLogin, a.buildLogin(), true, true)
	a.root.AddPage(pageBrowser, a.buildBrowser(), true, false)
	a.root.AddPage(pageDetails, a.buildDetails(), true, false)
	a.root.AddPage(pageLibrary, a.buildLibrary(), true, false)
	a.root.AddPage(pageEdit, a.buildEdit(), true, false)
	a.root.AddPage(pageChat, a.buildChat(), true, false)
	a.root.AddPage(pageNotices, a.buildNotices(), true, false)
	a.root.AddPage(pageHelp, a.help, true, false)
	a.current = pageLogin

	frame := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(a.header, 1, 0, false).
		AddItem(a.root, 0, 1, true).
		AddItem(a.message, 1, 0, false).
		AddItem(tview.NewTextView().SetText(
			" F1 Help  F2 Browse  F3 Library  F4 Chat  F5 Alerts  F10 Logout  Esc Back  Ctrl+C Quit (or Alt+1..5)"),
			1, 0, false)

	a.ui.SetRoot(frame, true).SetInputCapture(a.globalKeys)
	a.refreshHeader()
	return a
}

// SetScreen replaces the terminal, used by tests.
func (a *App) SetScreen(screen tcell.Screen) { a.ui.SetScreen(screen) }

// Run blocks until the user quits.
func (a *App) Run() error {
	err := a.ui.Run()
	a.closeSession()
	return err
}

// Stop ends the event loop.
func (a *App) Stop() { a.ui.Stop() }

// update runs fn on the event loop. Never call it from the event loop.
func (a *App) update(fn func()) { a.ui.QueueUpdateDraw(fn) }

// updateFor drops results that belong to a session the user already left.
func (a *App) updateFor(s *session, fn func()) {
	a.update(func() {
		if a.s == s {
			fn()
		}
	})
}

// call runs work in the background and applies its result on the event loop.
func (a *App) call(work func(ctx context.Context, api *API) error, done func(err error)) {
	s := a.s
	if s == nil {
		return
	}
	a.info("Loading...")
	go func() {
		ctx, cancel := context.WithTimeout(s.ctx, requestLimit)
		defer cancel()
		err := work(ctx, s.api)
		if s.ctx.Err() != nil {
			return
		}
		a.updateFor(s, func() {
			if IsUnauthorized(err) {
				a.logout("Session expired. Please log in again.")
				return
			}
			a.info("")
			done(err)
		})
	}()
}

func (a *App) info(text string)    { a.message.SetText(" " + tview.Escape(text)) }
func (a *App) success(text string) { a.message.SetText(" [green]" + tview.Escape(text) + "[-]") }
func (a *App) fail(text string)    { a.message.SetText(" [red]" + tview.Escape(text) + "[-]") }

func (a *App) show(page string) {
	if page != pageHelp && page != pageDetails && page != pageEdit {
		a.back = ""
	}
	a.current = page
	a.root.SwitchToPage(page)
	switch page {
	case pageLogin:
		a.ui.SetFocus(a.login.form)
	case pageBrowser:
		if a.browser.table.GetRowCount() > 1 {
			a.ui.SetFocus(a.browser.table)
		} else {
			a.ui.SetFocus(a.browser.search)
		}
	case pageDetails:
		a.ui.SetFocus(a.details.form)
	case pageLibrary:
		a.ui.SetFocus(a.library.table)
	case pageChat:
		if a.s != nil && a.s.room != "" {
			a.ui.SetFocus(a.chat.input)
		} else {
			a.ui.SetFocus(a.chat.room)
		}
	case pageNotices:
		a.ui.SetFocus(a.notices.text)
	case pageHelp:
		a.renderHelp()
		a.ui.SetFocus(a.help)
	}
}

func (a *App) globalKeys(ev *tcell.EventKey) *tcell.EventKey {
	if a.s == nil { // only the login screen exists
		return ev
	}
	key := ev.Key()
	if ev.Modifiers()&tcell.ModAlt != 0 && key == tcell.KeyRune && ev.Rune() >= '1' && ev.Rune() <= '5' {
		key = tcell.KeyF1 + tcell.Key(ev.Rune()-'1')
	}
	if key == tcell.KeyEscape || (key >= tcell.KeyF1 && key <= tcell.KeyF5) {
		a.info("") // a status message belongs to the screen it appeared on
	}
	switch key {
	case tcell.KeyF1:
		if a.current != pageHelp {
			a.back = a.current
		}
		a.show(pageHelp)
	case tcell.KeyF2:
		a.show(pageBrowser)
	case tcell.KeyF3:
		a.openLibrary()
	case tcell.KeyF4:
		a.show(pageChat)
	case tcell.KeyF5:
		a.show(pageNotices)
	case tcell.KeyF10:
		a.logout("Logged out.")
	case tcell.KeyEscape:
		switch {
		case a.current == pageEdit:
			a.show(pageLibrary)
		case (a.current == pageHelp || a.current == pageDetails) && a.back != "":
			a.show(a.back)
		default:
			a.show(pageBrowser)
		}
	default:
		return ev
	}
	return nil
}

// startSession is called on the event loop after a successful login.
func (a *App) startSession(username, token string) {
	ctx, cancel := context.WithCancel(context.Background())
	s := &session{
		username: username, token: token, api: a.api.WithToken(token), ctx: ctx, cancel: cancel,
		tcpState: tcpclient.StateConnecting, udpState: udp.StateOff, chatState: "not connected",
	}
	a.s = s

	go tcpclient.Run(ctx, a.cfg.TCPAddr, token, tcpclient.Handlers{
		OnState: func(state string) {
			a.updateFor(s, func() {
				s.tcpState = state
				a.refreshHeader()
				// Events are not queued by the server: reload after (re)connecting.
				if state == tcpclient.StateConnected {
					a.reloadLibrary()
				}
			})
		},
		OnProgress: func(ev tcpclient.Event) {
			a.updateFor(s, func() { a.applyProgress(ev) })
		},
	}, tcpclient.Options{})

	client, err := udp.NewClient(a.cfg.UDPAddr, token, udp.ClientHandlers{
		OnStatus: func(state string) {
			a.updateFor(s, func() {
				s.udpState = state
				a.refreshHeader()
				a.renderNotices()
			})
		},
		OnChapter: func(m udp.Message) {
			a.updateFor(s, func() { a.addNotice(m) })
		},
	})
	if err != nil {
		s.udpState = "unavailable: " + err.Error()
	} else {
		s.udp = client
		go func() { _ = client.Subscribe() }() // its status callback must be off the loop
	}

	a.refreshHeader()
	a.show(pageBrowser)
	a.success("Welcome, " + username + ".")
	a.loadCatalog()
}

// closeSession releases connections. None of the Close calls block on handlers.
func (a *App) closeSession() {
	s := a.s
	if s == nil {
		return
	}
	a.s = nil
	s.cancel()
	if s.udp != nil {
		s.udp.Close()
	}
	if s.chat != nil {
		s.chat.Close()
	}
}

// logout forgets the token and every piece of user data on screen.
func (a *App) logout(reason string) {
	a.closeSession()
	a.entries, a.results, a.catalog = nil, nil, map[string]Manga{}
	a.browser.search.SetText("")
	a.browser.table.Clear()
	a.library.table.Clear()
	a.chat.log.Clear()
	a.chat.room.SetText("general")
	a.chat.input.SetText("")
	a.notices.items = nil
	a.renderNotices()
	a.resetLogin()
	a.refreshHeader()
	a.show(pageLogin)
	a.info(reason)
}

func (a *App) refreshHeader() {
	if a.s == nil {
		a.header.SetText(" [::b]MangaHub[::-]  not logged in")
		return
	}
	a.header.SetText(fmt.Sprintf(" [::b]MangaHub[::-]  %s | TCP sync: %s | UDP alerts: %s | Chat: %s",
		tview.Escape(a.s.username), tview.Escape(a.s.tcpState), tview.Escape(a.s.udpState), tview.Escape(a.s.chatState)))
	if a.current == pageHelp {
		a.renderHelp()
	}
}

func (a *App) renderHelp() {
	var b strings.Builder
	if s := a.s; s != nil {
		fmt.Fprintf(&b, "[::b]Connections[::-]\n")
		fmt.Fprintf(&b, "  HTTP API    %s\n", tview.Escape(a.cfg.APIURL))
		fmt.Fprintf(&b, "  TCP sync    %s  (%s)\n", tview.Escape(a.cfg.TCPAddr), tview.Escape(s.tcpState))
		fmt.Fprintf(&b, "  UDP alerts  %s  (%s)\n", tview.Escape(a.cfg.UDPAddr), tview.Escape(s.udpState))
		fmt.Fprintf(&b, "  Chat        %s\n\n", tview.Escape(s.chatState))
	}
	b.WriteString(`[::b]Keys[::-]
  F1..F5 / Alt+1..5  switch screens        Esc  back        F10  logout
  Tab / Shift+Tab    move between fields   Enter  select
  Browse   type a query, Enter to search; Enter on a row opens details
  Library  Enter edits progress; r reloads
  Chat     enter a room name and press Enter, then type messages
  Alerts   s subscribes, u unsubscribes
`)
	a.help.SetText(b.String())
}
